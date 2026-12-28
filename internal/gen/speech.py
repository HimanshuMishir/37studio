"""What 37Studio's local voices share. Go runs this file with an engine's own script (kokoro.py, maya.py) after it.

Reads {"text", "voice", "out"} as JSON on stdin, writes a 24 kHz mono WAV to out, and prints one JSON line with each
sentence's start and end in seconds.
"""
import json
import os
import re
import socket
import sys
import wave

RATE = 24000
LONGEST = 400  # characters per utterance: the models cut off or drift on longer ones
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


TAG = r"\[[a-z ]+\]"  # a delivery tag, like [excited]


def join_short(pieces, shortest):
    """Groups a sentence of under `shortest` letters with the next one, or with the one before where the next would make
    the group too long or there is none. Each group is spoken in one go."""
    def size(group):
        return len(" ".join(group))

    out, held = [], []
    for piece in pieces:
        if held and size(held + [piece]) > LONGEST:
            out.append(held)
            held = []
        held = held + [piece]
        if len(re.sub(TAG, "", " ".join(held)).strip()) >= shortest:
            out.append(held)
            held = []
    if held:
        out.append(held)
    joined = []
    for group in out:
        short = len(re.sub(TAG, "", " ".join(group)).strip()) < shortest
        if short and joined and size(joined[-1] + group) <= LONGEST:
            joined[-1] = joined[-1] + group
        else:
            joined.append(group)
    return joined


def cuts(letters, loudness):
    """Where one sentence of a group gives way to the next: the quietest moment near its share of the letters.
    loudness: the group's level in steps of 10 ms. Answers in steps, one fewer than there are sentences."""
    out, said = [], 0
    for n in letters[:-1]:
        said += n
        guess, last = int(len(loudness) * said / sum(letters)), out[-1] + 1 if out else 1
        near = range(max(last, guess - 70), min(len(loudness), guess + 70)) or [min(last, len(loudness))]
        # the middle of 150 ms of quiet, so the dip inside a word doesn't pass for a pause
        out.append(min(near, key=lambda i: (sum(loudness[max(0, i - 7):i + 8]), abs(i - guess))))
    return out


def main(load, pad, shortest=0):
    """load(voice) answers with a function that speaks one sentence, as samples or None. pad: seconds kept around each.
    shortest: letters under which a sentence is spoken together with its neighbour, for a model that garbles short ones;
    each still gets its own timing."""
    # Only the answer goes to stdout. The libraries print there, and so does the pip that fetches Kokoro's English word
    # list on first use, so the descriptor itself has to move, not just sys.stdout.
    answer = os.fdopen(os.dup(1), "w")
    os.dup2(2, 1)
    req = json.loads(sys.stdin.buffer.read())

    # Model downloads try IPv4 first: where IPv6 is offered but doesn't work, Python waits minutes on each address.
    lookup = socket.getaddrinfo
    socket.getaddrinfo = lambda *a, **k: sorted(lookup(*a, **k), key=lambda found: found[0] != socket.AF_INET)

    import numpy as np

    say = load(req["voice"])
    audio, segments, at = [], [], 0
    for group in join_short(sentences(req["text"]), shortest):
        spoken = say(" ".join(group))
        if spoken is None:
            continue
        # The models pad both ends with silence, which adds up between sentences: keep only a little of it.
        loud = np.flatnonzero(np.abs(spoken) > 0.005)
        if not loud.size:
            continue
        keep = int(RATE * pad)
        spoken = spoken[max(0, loud[0] - keep):loud[-1] + 1 + keep]
        captions = [" ".join(re.sub(TAG, " ", text).split()) for text in group]  # without delivery tags like [excited]
        captions = [c for c in captions if c] or [""]
        step = RATE // 100
        level = np.abs(spoken[:spoken.size // step * step]).reshape(-1, step).mean(axis=1).tolist()
        edges = [0] + [c * step for c in cuts([len(c) for c in captions], level)] + [spoken.size]
        for caption, start, end in zip(captions, edges, edges[1:]):
            segments.append({"start": round((at + start) / RATE, 3), "end": round((at + end) / RATE, 3), "text": caption})
        audio.append(spoken)
        at += spoken.size
    if not audio:
        sys.exit("The voice found nothing it can say in this script.")

    samples = np.concatenate(audio)
    samples = samples / max(1.0, float(np.abs(samples).max()))
    with wave.open(req["out"], "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(RATE)
        w.writeframes((samples * 32767).astype("<i2").tobytes())
    answer.write(json.dumps({"segments": segments}) + "\n")
    answer.close()
