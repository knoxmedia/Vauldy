#!/usr/bin/env python3
"""Extract a single JPEG frame for poster capture.

Fallback when the bundled ffmpeg cannot software-decode a codec
(notably AV1 builds without libdav1d/libaom). Uses PyAV from the
recognition venv.

Usage: poster_frame.py <input> <output.jpg> <seek_seconds>
"""
from __future__ import annotations

import os
import sys


def main(argv: list[str]) -> int:
    if len(argv) != 4:
        print("usage: poster_frame.py <input> <output.jpg> <seek_seconds>", file=sys.stderr)
        return 2
    src, dst, seek_raw = argv[1], argv[2], argv[3]
    try:
        snap = float(seek_raw)
    except ValueError:
        print(f"invalid seek_seconds: {seek_raw}", file=sys.stderr)
        return 2
    if snap < 0:
        snap = 0.0

    try:
        import av
    except ImportError:
        print("PyAV (av) is not installed", file=sys.stderr)
        return 3

    container = av.open(src)
    try:
        streams = container.streams.video
        if not streams:
            print("no video stream", file=sys.stderr)
            return 4
        stream = streams[0]
        # stream= seek uses stream time_base units; without stream, usec.
        if stream.time_base is not None and float(stream.time_base) > 0:
            offset = int(round(snap / float(stream.time_base)))
            container.seek(offset, stream=stream)
        else:
            container.seek(int(snap * 1_000_000))
        for frame in container.decode(stream):
            image = frame.to_image()
            # Ensure parent dir exists (caller usually creates it).
            parent = os.path.dirname(dst)
            if parent:
                os.makedirs(parent, exist_ok=True)
            image.save(dst, format="JPEG", quality=90)
            if not os.path.isfile(dst) or os.path.getsize(dst) <= 0:
                print("wrote empty jpeg", file=sys.stderr)
                return 5
            return 0
        print("no frame decoded", file=sys.stderr)
        return 6
    finally:
        container.close()


if __name__ == "__main__":
    sys.exit(main(sys.argv))
