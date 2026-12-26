"""37Studio's Edge voiceover: Microsoft's online neural voices through edge-tts. Free, but the script goes to Microsoft.

Reads {"text", "voice", "out"} as JSON on stdin, writes an MP3 to out, and prints one JSON line with each sentence's
start and end in seconds.
"""
import asyncio
import json
import sys

import edge_tts


async def main():
    req = json.loads(sys.stdin.buffer.read())
    segments = []
    with open(req["out"], "wb") as f:
        async for chunk in edge_tts.Communicate(req["text"], req["voice"], boundary="SentenceBoundary").stream():
            if chunk["type"] == "audio":
                f.write(chunk["data"])
            elif chunk["type"] == "SentenceBoundary":  # times come in 100 ns ticks
                start, length = chunk["offset"] / 1e7, chunk["duration"] / 1e7
                segments.append({"start": round(start, 3), "end": round(start + length, 3), "text": chunk["text"].strip()})
    print(json.dumps({"segments": segments}))


asyncio.run(main())
