"""37Studio's natural Hindi voiceover: Maya-2-Native (Apache-2.0) on Apple's MLX. Free; the script never leaves the Mac.

Runs after speech.py. The model (about 3.3 GB) downloads from Hugging Face on first use.
"""


def load(voice):
    import fcntl

    import mlx.core as mx
    import numpy as np
    from mlx_audio.tts.utils import load as load_model

    # One at a time across projects: two copies of the model would push a small Mac deep into swap.
    load.lock = open(os.path.join(sys.prefix, "37studio-lock"), "w")  # noqa: F821 -- os and sys come from speech.py
    fcntl.flock(load.lock, fcntl.LOCK_EX)
    mx.set_cache_limit(200 * 2**20)
    model = load_model("aruntemme/maya2-native-mlx-8bit")

    def say(text):
        mx.random.seed(7)  # the same script sounds the same each time
        parts = [np.array(r.audio).reshape(-1) for r in model.generate(text, voice=voice.removeprefix("maya_"), lang_code="hi")]
        return np.concatenate(parts) if parts else None

    return say


main(load, pad=0.15)  # noqa: F821 -- from speech.py
