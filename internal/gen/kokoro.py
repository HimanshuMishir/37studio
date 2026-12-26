"""37Studio's local voiceover: Kokoro-82M (Apache-2.0 code and weights). Free; the script never leaves the machine.

Reads {"text", "voice", "out"} as JSON on stdin, writes a 24 kHz mono WAV to out, and prints one JSON line with each
sentence's start and end in seconds. The model (about 330 MB) and each voice download from Hugging Face on first use.
"""
import json
import os
import re
import sys
import wave

RATE = 24000
LONGEST = 400  # characters per utterance: Kokoro cuts off longer ones outside English
# Full stops that don't end a sentence; splitting after them makes the voice stumble mid-name.
ABBREVIATIONS = set("mr mrs ms dr prof sr jr st mt rev inc ltd co corp dept est vs etc eg ie e.g i.e fig vol no approx a.m p.m u.s u.k".split())


def ends_in_abbreviation(text):
    if not text.endswith("."):
        return False
    word = text.split()[-1][:-1].lower().strip("(\"'’")
    return word in ABBREVIATIONS or (len(word) == 1 and word.isalpha())  # or an initial: J. R. Smith


def sentences(text):
    """Splits a script where a speaker would pause, so every sentence gets its own timing."""
    merged, marker = [], ""
    for piece in re.split(r"\n\s*\n|(?<=[.!?।])\s+", text):
        piece = " ".join(piece.split())
        if not piece:
            continue
        if marker:
            piece, marker = marker + " " + piece, ""
        if re.fullmatch(r"(\d{1,3}|[ivxIVX]{1,5})[.)]", piece):
            marker = piece  # "1." belongs to the item after it
        elif merged and ends_in_abbreviation(merged[-1]) and len(merged[-1]) + len(piece) < LONGEST:
            merged[-1] += " " + piece
        else:
            merged.append(piece)
    if marker:
        merged.append(marker)
    out = []
    for piece in merged:
        line = ""
        for word in piece.split():
            if line and len(line) + len(word) + 1 > LONGEST:
                out.append(line)
                line = ""
            line = (line + " " + word).strip()
        out.append(line)
    return out


def main():
    # Only the answer goes to stdout. The libraries print there, and so does the pip that fetches the English word list
    # on first use, so the descriptor itself has to move, not just sys.stdout.
    answer = os.fdopen(os.dup(1), "w")
    os.dup2(2, 1)
    req = json.loads(sys.stdin.buffer.read())

    import numpy as np
    from kokoro import KPipeline

    pipeline = KPipeline(lang_code=req["voice"][0], repo_id="hexgrad/Kokoro-82M")
    audio, segments, at = [], [], 0
    for text in sentences(req["text"]):
        parts = [r.audio.detach().cpu().numpy() for r in pipeline(text, voice=req["voice"], split_pattern=None) if r.audio is not None]
        if not parts:
            continue
        spoken = np.concatenate(parts)
        # The model pads both ends with silence, which adds up between sentences: keep 40 ms of it.
        loud = np.flatnonzero(np.abs(spoken) > 0.005)
        if not loud.size:
            continue
        keep = RATE * 40 // 1000
        spoken = spoken[max(0, loud[0] - keep):loud[-1] + 1 + keep]
        segments.append({"start": round(at / RATE, 3), "end": round((at + spoken.size) / RATE, 3), "text": text})
        audio.append(spoken)
        at += spoken.size
    if not audio:
        sys.exit("Kokoro found nothing it can say in this script.")

    samples = np.concatenate(audio)
    samples = samples / max(1.0, float(np.abs(samples).max()))
    with wave.open(req["out"], "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(RATE)
        w.writeframes((samples * 32767).astype("<i2").tobytes())
    answer.write(json.dumps({"segments": segments}) + "\n")
    answer.close()


if __name__ == "__main__":
    main()
