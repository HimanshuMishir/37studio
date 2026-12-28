"""37Studio's local voiceover: Kokoro-82M (Apache-2.0 code and weights). Free; the script never leaves the machine.

Runs after speech.py. The model (about 330 MB) and each voice download from Hugging Face on first use.
"""


def load(voice):
    import numpy as np
    from kokoro import KPipeline

    pipeline = KPipeline(lang_code=voice[0], repo_id="hexgrad/Kokoro-82M")

    def say(text):
        parts = [r.audio.detach().cpu().numpy() for r in pipeline(text, voice=voice, split_pattern=None) if r.audio is not None]
        return np.concatenate(parts) if parts else None

    return say


main(load, pad=0.04)  # noqa: F821 -- from speech.py
