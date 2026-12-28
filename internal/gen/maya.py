"""37Studio's natural Hindi voiceover: Maya-2-Native (Apache-2.0) on Apple's MLX. Free; the script never leaves the Mac.

Runs after speech.py. The first run downloads the model (about 3.7 GB with its audio codec) from Hugging Face and slims
it from 3.3 GB in memory to 1.9 GB, so that it fits an 8 GB Mac: the main network goes to 6 bits, the parts that make
the detail of the sound to 8, and what a named voice never uses (word vectors, the codec's encoder) isn't loaded.
At 4 bits Ishwari and Vrinda garbled words, and with 4 bits for everything it skipped them.

It reaches into mlx-audio's own classes, so maya.go pins that package.
"""
# ruff: noqa: F821 -- os, sys, json and main come from speech.py
import fcntl
import pathlib
import shutil
import struct

import mlx.core as mx
import mlx.nn as nn
import numpy as np

# Pinned, because slim() knows how these files are laid out. Changing one needs a new name for HOME (and mayaModel in maya.go).
MODEL = "aruntemme/maya2-native-mlx-8bit"
MODEL_REVISION = "ee18411e5f4f69dcd526b66d2b18dbb8e2f21c8e"
CODEC_REVISION = "2bfc9ae6e89079a5cc7ed2a68436010d91a3d289"
HOME = pathlib.Path(sys.prefix) / "maya2-slim"


def slim():
    """Downloads the model and writes the small copy, one part at a time so this fits in memory too."""
    from huggingface_hub import snapshot_download

    cache = pathlib.Path(sys.prefix) / "download"
    src = pathlib.Path(snapshot_download(MODEL, revision=MODEL_REVISION, cache_dir=cache, allow_patterns=["config.json", "model.safetensors", "backbone/tokenizer.json"]))
    config = json.loads((src / "config.json").read_text())
    codec = pathlib.Path(snapshot_download(config["codec_repo"], revision=CODEC_REVISION, cache_dir=cache, allow_patterns=[config["codec_filename"]]))
    out = HOME.with_name("maya2-slim.part")
    shutil.rmtree(out, ignore_errors=True)
    out.mkdir()

    weights, part, count = mx.load(str(src / "model.safetensors")), {}, 0  # lazy: each is read when it is saved
    words = "backbone.lm.model.embed_tokens."
    mx.save_safetensors(str(out / "words.safetensors"), {k: weights.pop(words + k) for k in ("weight", "scales", "biases")})

    def small(x, bits):
        q, scales, biases = mx.quantize(x.astype(mx.float32), 64, bits)
        return {"weight": q, "scales": scales.astype(mx.float16), "biases": biases.astype(mx.float16)}

    for key in sorted(weights):
        if key not in weights or key.startswith("depth.spk_proj_campp"):
            continue
        name = key.rsplit(".", 1)[0]
        if name + ".scales" in weights:
            whole = mx.dequantize(*(weights.pop(f"{name}.{k}") for k in ("weight", "scales", "biases")), 64, 8)
            new = {f"{name}.{k}": v for k, v in small(whole, 6).items()}
        else:
            x = weights.pop(key)
            detail = key.startswith(("depth.groups.", "depth.heads.", "depth.cross.", "depth.code_", "depth.in_proj.", "audio_in.table."))
            new = {f"{name}.{k}": v for k, v in small(x, 8).items()} if detail and x.ndim == 2 else {key: x}
        mx.eval(list(new.values()))
        part.update(new)
        if sum(v.nbytes for v in part.values()) > 150e6:
            mx.save_safetensors(str(out / f"part-{count:02d}.safetensors"), part)
            part, count = {}, count + 1
    mx.save_safetensors(str(out / f"part-{count:02d}.safetensors"), part)
    shutil.copy(src / "config.json", out)
    shutil.copy(src / "backbone/tokenizer.json", out)
    shutil.copy(codec / config["codec_filename"], out / "codec.safetensors")
    shutil.rmtree(HOME, ignore_errors=True)
    out.rename(HOME)
    shutil.rmtree(cache, ignore_errors=True)


class Words(nn.Module):
    """The word vectors, 423 MB: a script needs a few dozen rows, so read just those from disk."""

    def __init__(self, path):
        super().__init__()
        with open(path, "rb") as f:
            size = struct.unpack("<Q", f.read(8))[0]
            header = json.loads(f.read(size))
        self._rows = {k: (np.memmap(path, mode="r", dtype=np.uint32 if v["dtype"] == "U32" else np.uint16,
                                    offset=8 + size + v["data_offsets"][0], shape=tuple(v["shape"])), v["dtype"])
                      for k, v in header.items() if k != "__metadata__"}

    def __call__(self, ids):
        ids = np.asarray(ids)

        def rows(k):
            table, dtype = self._rows[k]
            x = mx.array(np.array(table[ids]))
            return x.view(mx.bfloat16) if dtype == "BF16" else x

        return mx.dequantize(rows("weight"), rows("scales"), rows("biases"), 64, 8)


class Tokenizer:
    """What the model asks of a tokenizer, without loading all of transformers for it."""

    def __init__(self, path):
        import tokenizers

        self._t = tokenizers.Tokenizer.from_file(str(path))

    def encode(self, text, add_special_tokens=False):
        return self._t.encode(text, add_special_tokens=add_special_tokens).ids

    def convert_tokens_to_ids(self, token):
        return self._t.token_to_id(token)


def load_model():
    from mlx_audio.codec.models.mimi import Mimi
    from mlx_audio.codec.models.mimi.mimi import mimi_202407
    from mlx_audio.tts.models.maya2.config import ModelConfig
    from mlx_audio.tts.models.maya2.maya2 import Model

    model = Model(ModelConfig.from_dict(json.loads((HOME / "config.json").read_text())))
    model.backbone.lm.model.embed_tokens = Words(HOME / "words.safetensors")
    del model.depth.spk_proj_campp
    weights = {}
    for f in sorted(HOME.glob("part-*.safetensors")):
        weights.update(mx.load(str(f)))
    nn.quantize(model, class_predicate=lambda name, _: name + ".scales" in weights
                and {"group_size": 64, "bits": 6 if name.startswith("backbone.") else 8})
    model.load_weights(list(weights.items()), strict=True)
    model.depth.set_dtype(mx.float16)
    model.eval()
    mx.eval(model.parameters())
    model._tokenizer = Tokenizer(HOME / "tokenizer.json")

    codec = Mimi(mimi_202407(32))
    for unused in ("encoder", "encoder_transformer", "downsample"):
        delattr(codec, unused)
    codec.load_pytorch_weights(str(HOME / "codec.safetensors"), strict=False)
    codec.eval()
    mx.eval(codec.parameters())
    model._codec = codec
    return model


def load(voice):
    # One at a time across projects: two copies of the model would push a small Mac deep into swap.
    load.lock = open(os.path.join(sys.prefix, "37studio-lock"), "w")
    fcntl.flock(load.lock, fcntl.LOCK_EX)
    mx.set_cache_limit(100 * 2**20)
    if not HOME.exists():
        slim()
    model = load_model()

    def say(text):
        mx.random.seed(7)  # the same script sounds the same each time
        # Maya's own default, 0.9, garbled words about twice as often in Ishwari's and Vrinda's voices.
        parts = [np.array(r.audio).reshape(-1) for r in model.generate(text, voice=voice.removeprefix("maya_"), lang_code="hi", temperature=0.6)]
        return np.concatenate(parts) if parts else None

    return say


main(load, pad=0.15, shortest=30)  # on its own, a line like "अरे वाह!" comes out as babble
