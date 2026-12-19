# The Python candidates of the scan Gear, for devkit gearbench (bench/native.yaml) and for the reference outputs in
# tests/sources. Run from bench/ with the pinned packages of bench/native.yaml:
#
#   uv run --no-project --python 3.14 --with opencv-contrib-python-headless==5.1.0.95 --with doxapy==0.9.9 \
#     --with scikit-image==0.26.0 --with numpy==2.5.5 --with pillow==13.0.0 --with deskew==1.6.1 \
#     python -I native/scan_parts.py export ../tests/sources
#   ... python -I native/scan_parts.py <candidate> <part>
#
# export writes what OpenCV, doxa and scikit-image give on the inputs of tests/cases (gears/README.md section 2.4 of
# launchpad: the outputs of references in another runtime are stored, the scripts that made them need not run in CI).
# The bench mode runs one candidate on the cases of one part and prints, per devkit v0.17.0 gearbench, "value <ns>
# <cpu-ns> <B>" per sample, "mem <bytes>" when GEARBENCH_MEM=1 and "cases <passed>/<total>".
import base64
import io
import json
import os
import sys
import time
import tracemalloc

import cv2
import doxapy
import numpy as np
import skimage
from PIL import Image
from skimage import exposure, filters, measure

# One thread for OpenCV, as the Gear runs each page on one goroutine (README.md, 上限、内存与时间).
cv2.setNumThreads(1)

VERSIONS = {
    "OpenCV": cv2.__version__,
    "doxa": "doxapy 0.9.9",
    "scikit-image": skimage.__version__,
}
RUNTIME = f"CPython {sys.version.split()[0]}, numpy {np.__version__}, Pillow 13.0.0"


def cases(tests, op):
    with open(os.path.join(tests, "cases", op + ".json"), encoding="utf-8") as f:
        return json.load(f)["cases"]


def gray(c):
    im = Image.open(io.BytesIO(base64.b64decode(c["value"])))
    return np.array(im.convert("L"), np.uint8, order="C")


def rgb(c):
    im = Image.open(io.BytesIO(base64.b64decode(c["value"])))
    return np.array(im.convert("RGB"), np.uint8, order="C")


def png(a):
    b = io.BytesIO()
    Image.fromarray(a).save(b, "PNG", optimize=True)
    return base64.b64encode(b.getvalue()).decode()


def binary(mask_ink):
    return np.where(mask_ink, 0, 255).astype(np.uint8)


def doxa(algorithm, g, **params):
    out = np.empty(g.shape, np.uint8)
    b = doxapy.Binarization(algorithm)
    b.initialize(g)
    b.to_binary(out, params)
    return out


def binarizers(note, g, params):
    """Each reference's output for a binarize case: ink 0, paper 255."""
    p = params.get("binarize", {})
    method = p.get("method", "sauvola")
    win = p.get("window", 15)
    out = {}
    if method == "otsu":
        out["doxa"] = doxa(doxapy.Binarization.Algorithms.OTSU, g)
        _, out["OpenCV"] = cv2.threshold(g, 0, 255, cv2.THRESH_BINARY + cv2.THRESH_OTSU)
        out["scikit-image"] = binary(g <= filters.threshold_otsu(g))
    elif method == "sauvola":
        k = p.get("k", 0.2)
        out["doxa"] = doxa(doxapy.Binarization.Algorithms.SAUVOLA, g, window=win, k=k)
        out["scikit-image"] = binary(g <= filters.threshold_sauvola(g, window_size=win, k=k, r=128))
    elif method == "wolf":
        k = p.get("k", 0.5)
        out["doxa"] = doxa(doxapy.Binarization.Algorithms.WOLF, g, window=win, k=k)
    return out


def export(tests, out_dir):
    entries = {"OpenCV": [], "doxa": [], "scikit-image": []}
    for c in cases(tests, "process"):
        note, params = c["note"], c.get("params", {})
        if note.startswith("binarize:"):
            for name, a in binarizers(note, gray(c), params).items():
                entries[name].append({"case": note, "image": png(a)})
        elif note.startswith("denoise:"):
            r = params["denoise"].get("radius", 1)
            entries["OpenCV"].append({"case": note, "image": png(cv2.medianBlur(rgb(c), 2 * r + 1)[:, :, 0])})
        elif note.startswith("enhance: clahe"):
            e = params["enhance"]
            clahe = cv2.createCLAHE(clipLimit=e.get("clip_limit", 2.0), tileGridSize=(e.get("tiles", 8), e.get("tiles", 8)))
            entries["OpenCV"].append({"case": note, "image": png(clahe.apply(gray(c)))})
    for c in cases(tests, "assessQuality"):
        if c["value"] and c["note"].startswith(("a sharp scan", "a scan blurred", "blur:")):
            entries["scikit-image"].append({"case": c["note"], "blur_effect": round(float(measure.blur_effect(gray(c).astype(np.float64) / 255)), 6)})
    settings = {
        "OpenCV": "threshold with THRESH_OTSU; medianBlur; createCLAHE(clipLimit, tileGridSize) on the luma; one thread",
        "doxa": "Binarization OTSU, SAUVOLA (window, k), WOLF (window, k) on the luma",
        "scikit-image": "threshold_otsu, threshold_sauvola (window_size, k, r=128) on the luma, ink at or below the threshold; measure.blur_effect (h_size 11) on the luma in [0, 1]",
    }
    os.makedirs(out_dir, exist_ok=True)
    for name, es in entries.items():
        doc = {"reference": {"name": name, "version": VERSIONS[name], "runtime": RUNTIME, "settings": settings[name]}, "entries": es}
        with open(os.path.join(out_dir, name.lower() + ".json"), "w", encoding="utf-8") as f:
            json.dump(doc, f, indent=1, ensure_ascii=False)
            f.write("\n")


def main():
    if sys.argv[1] == "export":
        export(os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "tests"), sys.argv[2])
        return
    sys.exit("usage: scan_parts.py export <dir> | <candidate> <part>")


if __name__ == "__main__":
    main()
