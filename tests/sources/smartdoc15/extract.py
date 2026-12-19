# Extracts the frames of tests/sources/smartdoc15 from the sample dataset of the ICDAR 2015 SmartDoc competition,
# challenge 1 (https://zenodo.org/records/1230218, sampleDataset.tar.gz, sha256
# 90d1a64f476ffe290ebbddf4337e108d471b9c25420551223f447db972844a9a, CC BY 4.0): the first, middle and last frame of
# each of its three videos, scaled to half size (INTER_AREA) and written as JPEG quality 90, with the page's corners of
# the ground truth halved. Run with the packages of bench/native.yaml:
#
#   python -I extract.py <sampleDataset dir> <out dir>
import json
import os
import sys
import xml.etree.ElementTree as ET

import cv2

src, out = sys.argv[1], sys.argv[2]
entries = []
for doc in ("datasheet001", "letter001", "magazine001"):
    gt = ET.parse(os.path.join(src, "input_sample_groundtruth", "background00_gt", doc + ".gt.xml")).getroot()
    frames = {int(f.get("index")): f for f in gt.iter("frame") if f.get("rejected") == "false"}
    cap = cv2.VideoCapture(os.path.join(src, "input_sample", "background00", doc + ".avi"))
    n = int(cap.get(cv2.CAP_PROP_FRAME_COUNT))
    for index in (1, n // 2, n):
        index = min(frames, key=lambda i: abs(i - index))
        cap.set(cv2.CAP_PROP_POS_FRAMES, index - 1)
        ok, frame = cap.read()
        if not ok:
            sys.exit(f"{doc}: frame {index} cannot be read")
        small = cv2.resize(frame, (frame.shape[1] // 2, frame.shape[0] // 2), interpolation=cv2.INTER_AREA)
        name = f"{doc}-{index:03d}.jpg"
        cv2.imwrite(os.path.join(out, name), small, [cv2.IMWRITE_JPEG_QUALITY, 90])
        pts = {p.get("name"): (float(p.get("x")) / 2, float(p.get("y")) / 2) for p in frames[index].iter("point")}
        entries.append({"file": name, "frame": index, "source": doc + ".avi", "corners": [pts[k] for k in ("tl", "tr", "br", "bl")]})
with open(os.path.join(out, "frames.json"), "w", encoding="utf-8") as f:
    json.dump({"dataset": "ICDAR 2015 SmartDoc challenge 1, sample", "url": "https://zenodo.org/records/1230218", "license": "CC-BY-4.0", "frames": entries}, f, indent=1)
    f.write("\n")
