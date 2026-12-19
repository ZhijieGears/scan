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

# One thread for OpenCV, as the Gear runs each page on one goroutine (./README.md, 上限、内存与时间).
cv2.setNumThreads(1)

VERSIONS = {
    "OpenCV": cv2.__version__,
    "doxa": "doxapy 0.9.9",
    "scikit-image": skimage.__version__,
    "Leptonica": "1.87.0",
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


def leptonica_export(cs):
    """Leptonica's angles for the deskew cases and its normalised page for the shadow case, from the C program."""
    import subprocess
    import tempfile

    cache = os.path.join(os.environ.get("XDG_CACHE_HOME", os.path.expanduser("~/.cache")), "scan-bench-leptonica")
    here = os.path.dirname(os.path.abspath(__file__))
    subprocess.run([os.path.join(here, "leptonica", "build.sh"), cache], check=True, stdout=sys.stderr)
    out = []
    env = dict(os.environ, GEARBENCH_COUNT="0")
    for c in cs:
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, "in.pnm")
            if c["note"].startswith("deskew:"):
                Image.fromarray(gray(c)).save(path, "PPM")
                r = subprocess.run([os.path.join(cache, "scan_lept"), "deskew", d, path], check=True, capture_output=True, text=True, env=env).stdout.split()
                out.append({"case": c["note"], "angle": None if r[2] != "ok" else round(float(r[3]), 4)})
            else:
                Image.fromarray(rgb(c)).save(path, "PPM")
                subprocess.run([os.path.join(cache, "scan_lept"), "shadow", d, path], check=True, capture_output=True, env=env)
                out.append({"case": c["note"], "image": png(np.array(Image.open(os.path.join(d, "0.pnm")).convert("L")))})
    return out


def export(tests, out_dir):
    entries = {"OpenCV": [], "doxa": [], "scikit-image": [], "Leptonica": []}
    lept = []
    for c in cases(tests, "process"):
        note, params = c["note"], c.get("params", {})
        if not note.startswith(("deskew:", "shadow: ", "crop: ", "binarize:", "denoise:", "enhance: clahe")):
            continue
        c = dict(c, pixels=rgb(c))
        if note.startswith("deskew:") or note.startswith("shadow: "):
            lept.append(c)
        if note in ("crop: perspective from the corners given", "crop: the size given replaces the size found"):
            spec = c["pages"][0]["image"]
            w = round(spec["width"]["near"] if "near" in spec["width"] else spec["width"]["min"])
            h = round(spec["height"]["near"] if "near" in spec["height"] else spec["height"]["min"])
            q = np.array([[p["x"], p["y"]] for p in params["crop"]["corners"]], np.float32)
            entries["OpenCV"].append({"case": note, "image": png(cv2.cvtColor(r_warp_cv((rgb(c), q, w, h)), cv2.COLOR_RGB2GRAY))})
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
        if "value" in c:
            c = dict(c, pixels=rgb(c))
        if c.get("value") and c["note"].startswith(("a sharp scan", "a scan blurred", "blur:")):
            entries["scikit-image"].append({"case": c["note"], "blur_effect": round(float(measure.blur_effect(gray(c).astype(np.float64) / 255)), 6)})
    entries["Leptonica"] = leptonica_export(lept)
    settings = {
        "Leptonica": "bench/native/leptonica/scan_lept.c: pixConvertTo1(160) and pixFindSkewSweepAndSearch (±45°, reductions 2 and 1); pixBackgroundNorm with its default tiles and thresholds, background 255",
        "OpenCV": "threshold with THRESH_OTSU; medianBlur; createCLAHE(clipLimit, tileGridSize) on the luma; getPerspectiveTransform and warpPerspective (INTER_LINEAR, white border) to the case's size, as luma; one thread",
        "doxa": "Binarization OTSU, SAUVOLA (window, k), WOLF (window, k) on the luma",
        "scikit-image": "threshold_otsu, threshold_sauvola (window_size, k, r=128) on the luma, ink at or below the threshold; measure.blur_effect (h_size 11) on the luma in [0, 1]",
    }
    os.makedirs(out_dir, exist_ok=True)
    for name, es in entries.items():
        runtime = "C, gcc 15.2.0 -O2, static (bench/native/leptonica/build.sh)" if name == "Leptonica" else RUNTIME
        doc = {"reference": {"name": name, "version": VERSIONS[name], "runtime": runtime, "settings": settings[name]}, "entries": es}
        with open(os.path.join(out_dir, name.lower() + ".json"), "w", encoding="utf-8") as f:
            json.dump(doc, f, indent=1, ensure_ascii=False)
            f.write("\n")



# The bench mode (bench/native.yaml). The cases of each part are those bench/cases selects for the Go candidates,
# plus the large input bench/geninputs writes (the same pixels).
TESTS = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "tests")


def want(c):
    return c["pages"][0]


def large(name):
    import subprocess
    import tempfile

    d = tempfile.mkdtemp()
    subprocess.run(["go", "run", "./geninputs", d], check=True, cwd=os.path.join(os.path.dirname(os.path.abspath(__file__)), ".."))
    out = np.array(Image.open(os.path.join(d, name + ".png")).convert("RGB"), np.uint8, order="C")
    for f in os.listdir(d):
        os.remove(os.path.join(d, f))
    os.rmdir(d)
    return out


LARGE = {
    "纠偏": ("deskew", "process", "deskew: Latin scan turned 6.5°", 5),
    "透视矫正": ("crop", "process", "crop: perspective from the corners given", 6.25),
    "去噪": ("denoise", "process", "denoise: salt-and-pepper noise on 4 % of the pixels", 6),
    "增强": ("enhance", "process", "enhance: clahe", 6),
    "二值化": ("binarize", "process", "binarize: sauvola under uneven light", 6),
    "去阴影": ("shadow", "process", "shadow: the paper becomes white and the shadow goes", 6),
    "页面边缘检测": ("page", "detectPage", "a page on a dark desk", 6.25),
    "模糊判定": ("blur", "assessQuality", "a sharp scan is acceptable", 6),
}

SELECT = {
    "纠偏": ("process", lambda c: c["note"].startswith("deskew: ")),
    "透视矫正": ("process", lambda c: c["note"] == "crop: perspective from the corners given"),
    "去噪": ("process", lambda c: c["note"].startswith("denoise: ")),
    "增强": ("process", lambda c: c["note"].startswith("enhance: ")),
    "二值化": ("process", lambda c: c["note"].startswith("binarize: ")),
    "去阴影": ("process", lambda c: c["note"] == "shadow: the paper becomes white and the shadow goes"),
    "页面边缘检测": ("detectPage", lambda c: "params" not in c),
    "模糊判定": ("assessQuality", lambda c: "pages" in c and "scan" in c["note"]),
}


def part_cases(part):
    op, sel = SELECT[part]
    out = [dict(c, pixels=rgb(c), factor=1) for c in cases(TESTS, op) if sel(c)]
    name, op, note, factor = LARGE[part]
    c = next(c for c in cases(TESTS, op) if c["note"] == note)
    out.append(dict(c, pixels=large(name), factor=factor, note="large: " + note))
    return out


def ref_of(c):
    spec = want(c)["image"]
    return np.array(Image.open(io.BytesIO(base64.b64decode(spec["ref"]))).convert("L"), np.float64)


def luma(a):
    a = a.astype(np.float64)
    return a if a.ndim == 2 else 0.299 * a[:, :, 0] + 0.587 * a[:, :, 1] + 0.114 * a[:, :, 2]


def at_size(a, h, w):
    """a read at the nearest pixel at h by w, as scancheck.Metric does."""
    ys = (np.arange(h) * a.shape[0]) // h
    xs = (np.arange(w) * a.shape[1]) // w
    return a[ys][:, xs]


def metric(name, got, ref):
    g = at_size(luma(got), *ref.shape)
    if name == "exact":
        return 1.0 if np.array_equal(np.round(g), np.round(ref)) else 0.0
    if name == "psnr":
        mse = float(((g - ref) ** 2).mean())
        return 99.0 if mse == 0 else 10 * np.log10(255 * 255 / mse)
    gi, ri = g < 128, ref < 128
    tp, fp, fn = float((gi & ri).sum()), float((gi & ~ri).sum()), float((~gi & ri).sum())
    if tp == 0:
        return 0.0
    p, r = tp / (tp + fp), tp / (tp + fn)
    return 2 * p * r / (p + r)


def image_ok(got, c, loose):
    """bench/kit ImageOK: a large input is compared with the reference scaled up bilinearly."""
    spec = want(c)["image"]
    ref = ref_of(c)
    m, lo = spec["metric"], float(spec["min"])
    if c["factor"] != 1:
        if m == "exact":
            return abs(got.shape[1] - c["factor"] * ref.shape[1]) <= c["factor"] + 1
        ref = np.array(Image.fromarray(ref.astype(np.uint8)).resize((got.shape[1], got.shape[0]), Image.BILINEAR), np.float64)
        lo -= loose
    return metric(m, got, ref) >= lo


def near(v, spec, scale=1.0):
    return abs(v - spec["near"] * scale) <= spec["within"] * scale + 1e-9


def gray(c):
    return np.ascontiguousarray(luma(c["pixels"]).round().astype(np.uint8))


def p_skew(c):
    return gray(c)


def ok_skew(angle, c):
    spec = want(c)["deskew"]["angle"]
    if not isinstance(spec, dict):
        return angle != angle or angle == spec
    d = (angle - spec["near"] + 45 + 3600) % 90 - 45
    return abs(d) <= spec["within"] + 1e-9


def r_deskew(g):
    from deskew import determine_skew

    # Steps of 0.1° (min_deviation of deskew 1.6.1), as the cases need; its default of 1.0 gives whole degrees.
    a = determine_skew(g, min_deviation=0.1)
    return float("nan") if a is None else -float(a)


def r_jdeskew(g):
    from jdeskew.estimator import get_angle

    # Its angle turns the page back, so the skew is its negative; it resizes to the height it is given (1024, as
    # jdeskew 0.4.2 documents for vertical_image_shape) before its Fourier transform.
    return -float(get_angle(g, angle_max=45, vertical_image_shape=1024))


def p_warp(c):
    f = c["factor"]
    q = np.array([[p["x"] * f, p["y"] * f] for p in c["params"]["crop"]["corners"]], np.float32)
    spec = want(c)["image"]
    w = round(spec["width"]["near"] * f)
    h = round(spec["height"].get("near", spec["height"].get("min")) * f)
    return c["pixels"], q, w, h


def r_warp_cv(x):
    m, q, w, h = x
    dst = np.array([[0, 0], [w, 0], [w, h], [0, h]], np.float32)
    H = cv2.getPerspectiveTransform(q, dst)
    return cv2.warpPerspective(m, H, (w, h), flags=cv2.INTER_LINEAR, borderMode=cv2.BORDER_CONSTANT, borderValue=(255, 255, 255))


def r_warp_sk(x):
    from skimage import transform

    m, q, w, h = x
    t = transform.ProjectiveTransform.from_estimate(np.array([[0, 0], [w, 0], [w, h], [0, h]], np.float64), q.astype(np.float64))
    return (transform.warp(m, t, output_shape=(h, w), order=1, cval=1.0) * 255).round().astype(np.uint8)


def r_median_cv(m):
    return cv2.medianBlur(m, 3)


def r_median_sk(m):
    from skimage.morphology import footprint_rectangle

    fp = footprint_rectangle((3, 3))
    return np.dstack([filters.median(m[:, :, k], fp, mode="nearest") for k in range(3)])


def p_enhance(c):
    return c["pixels"], c["params"]["enhance"].get("method", "stretch")


def r_enhance_cv(x):
    m, method = x
    g = cv2.cvtColor(m, cv2.COLOR_RGB2GRAY)
    if method == "clahe":
        return cv2.createCLAHE(clipLimit=2.0, tileGridSize=(8, 8)).apply(g)
    lo, hi = np.percentile(g, (1, 99), method="inverted_cdf")
    lut = np.clip((np.arange(256) - lo) * 255.0 / (hi - lo), 0, 255).round().astype(np.uint8)
    return cv2.LUT(g, lut)


def r_enhance_sk(x):
    m, method = x
    g = luma(m) / 255
    if method == "clahe":
        return (exposure.equalize_adapthist(g, kernel_size=(g.shape[0] // 8, g.shape[1] // 8), clip_limit=0.01) * 255).round().astype(np.uint8)
    lo, hi = np.percentile(g, (1, 99), method="inverted_cdf")
    return (exposure.rescale_intensity(g, in_range=(lo, hi), out_range=(0, 1)) * 255).round().astype(np.uint8)


def p_bin(c):
    p = c["params"]["binarize"]
    g = gray(c)
    method = p.get("method", "sauvola")
    win = p.get("window", max(15, round(min(g.shape) * 0.02)) | 1)
    return g, method, win | 1, p.get("k", 0.5 if method == "wolf" else 0.2)


def r_bin_doxa(x):
    g, method, win, k = x
    algo = {"otsu": doxapy.Binarization.Algorithms.OTSU, "sauvola": doxapy.Binarization.Algorithms.SAUVOLA, "wolf": doxapy.Binarization.Algorithms.WOLF}[method]
    return doxa(algo, g, **({} if method == "otsu" else {"window": win, "k": k}))


def r_bin_cv(x):
    g, method, _, _ = x
    if method != "otsu":
        raise ValueError(f"OpenCV {cv2.__version__} has no {method}")
    return cv2.threshold(g, 0, 255, cv2.THRESH_BINARY + cv2.THRESH_OTSU)[1]


def r_bin_sk(x):
    g, method, win, k = x
    if method == "otsu":
        return binary(g <= filters.threshold_otsu(g))
    if method == "sauvola":
        return binary(g <= filters.threshold_sauvola(g, window_size=win, k=k, r=128))
    raise ValueError(f"scikit-image {skimage.__version__} has no {method}")


def r_shadow_cv(m):
    win = max(15, round(0.04 * min(m.shape[:2])))
    kernel = cv2.getStructuringElement(cv2.MORPH_RECT, (win, win))
    out = np.empty_like(m)
    for k in range(3):
        ch = m[:, :, k]
        bg = cv2.blur(cv2.morphologyEx(ch, cv2.MORPH_CLOSE, kernel), (win, win))
        out[:, :, k] = cv2.divide(ch, bg, scale=255)
    return out


def r_page_cv(m):
    """The scanner of jscanify v1.4.0 and of the usual OpenCV recipe: Canny, the largest contour, its polygon of four."""
    h, w = m.shape[:2]
    f = max(1, -(-max(h, w) // 640))
    small = cv2.resize(m, (w // f, h // f), interpolation=cv2.INTER_AREA)
    g = cv2.GaussianBlur(cv2.cvtColor(small, cv2.COLOR_RGB2GRAY), (5, 5), 0)
    edges = cv2.Canny(g, 75, 200)
    contours, _ = cv2.findContours(edges, cv2.RETR_LIST, cv2.CHAIN_APPROX_SIMPLE)
    for cnt in sorted(contours, key=cv2.contourArea, reverse=True)[:5]:
        approx = cv2.approxPolyDP(cnt, 0.02 * cv2.arcLength(cnt, True), True)
        if len(approx) == 4 and cv2.contourArea(approx) > 0.1 * small.shape[0] * small.shape[1]:
            pts = approx.reshape(4, 2).astype(np.float64) * f
            s, d = pts.sum(1), np.diff(pts, axis=1).ravel()
            return True, [pts[s.argmin()], pts[d.argmin()], pts[s.argmax()], pts[d.argmax()]]
    return False, []


def ok_page(r, c):
    found, corners = r
    f = want(c)["found"]
    if found != f["found"]:
        return False
    return all(near(p[0], w["x"], c["factor"]) and near(p[1], w["y"], c["factor"]) for p, w in zip(corners, f.get("corners", [])))


def p_blur(c):
    g = gray(c).astype(np.float64)
    h, w = g.shape
    f = max(1, -(-max(h, w) // 2000))
    if f > 1:
        g = g[: h - h % f, : w - w % f].reshape(h // f, f, w // f, f).mean(axis=(1, 3))
    return g / 255


def ok_blur(v, c):
    if c["factor"] != 1:
        return 0 <= v <= 1
    spec = want(c)["scores"]["blur"]
    return near(v, spec) if "near" in spec else spec["min"] - 1e-9 <= v <= spec["max"] + 1e-9


def r_blur_sk(g):
    return float(measure.blur_effect(g))


def r_blur_lap(g):
    """The variance of the Laplacian, the usual OpenCV blur measure; not on the blur effect's scale."""
    return float(cv2.Laplacian(g, cv2.CV_64F).var())


def image_check(loose):
    return lambda got, c: image_ok(got, c, loose)


PARTS = {
    "纠偏": (p_skew, ok_skew, {"deskew": r_deskew, "jdeskew": r_jdeskew}),
    "透视矫正": (p_warp, image_check(4), {"OpenCV": r_warp_cv, "scikit-image": r_warp_sk}),
    "去噪": (lambda c: c["pixels"], image_check(0), {"OpenCV": r_median_cv, "scikit-image": r_median_sk}),
    "增强": (p_enhance, image_check(4), {"OpenCV": r_enhance_cv, "scikit-image": r_enhance_sk}),
    "二值化": (p_bin, image_check(0.05), {"doxa": r_bin_doxa, "OpenCV": r_bin_cv, "scikit-image": r_bin_sk}),
    "去阴影": (lambda c: c["pixels"], image_check(4), {"OpenCV": r_shadow_cv}),
    "页面边缘检测": (lambda c: c["pixels"], ok_page, {"OpenCV": r_page_cv}),
    "模糊判定": (p_blur, ok_blur, {"scikit-image": r_blur_sk, "OpenCV": r_blur_lap}),
}


def leptonica(part):
    """Leptonica 1.87.0 runs as a C program (native/leptonica): the inputs go to it as PNM files, the results come
    back as lines and files, and its own value and mem lines are passed on."""
    import subprocess
    import tempfile

    cache = os.path.join(os.environ.get("XDG_CACHE_HOME", os.path.expanduser("~/.cache")), "scan-bench-leptonica")
    here = os.path.dirname(os.path.abspath(__file__))
    subprocess.run([os.path.join(here, "leptonica", "build.sh"), cache], check=True, stdout=sys.stderr)
    mode = {"纠偏": "deskew", "去阴影": "shadow"}[part]
    cs = part_cases(part)
    with tempfile.TemporaryDirectory() as d:
        files = []
        for n, c in enumerate(cs):
            path = os.path.join(d, f"in{n}.pnm")
            Image.fromarray(gray(c) if mode == "deskew" else c["pixels"]).save(path, "PPM")
            files.append(path)
        out = subprocess.run([os.path.join(cache, "scan_lept"), mode, d, *files], check=True, capture_output=True, text=True, env=os.environ).stdout
        passed = 0
        for n, c in enumerate(cs):
            if mode == "deskew":
                line = next(x for x in out.splitlines() if x.startswith(f"result {n} "))
                _, _, status, angle, _ = line.split()
                passed += bool(ok_skew(float("nan") if status != "ok" else float(angle), c))
            else:
                passed += bool(image_ok(np.array(Image.open(os.path.join(d, f"{n}.pnm")).convert("RGB")), c, 4))
    print(f"cases {passed}/{len(cs)}")
    print("\n".join(x for x in out.splitlines() if x.startswith(("value ", "mem "))))


RUST = {
    ("imageproc", "透视矫正"): "warp-imageproc",
    ("imageproc", "去噪"): "median-imageproc",
    ("aktujo-scan", "页面边缘检测"): "page-aktujo",
    ("aktujo-scan", "纠偏"): "skew-aktujo",
    ("leptonica-rs", "纠偏"): "skew-leptonica-rs",
    ("leptonica-rs", "去阴影"): "shadow-leptonica-rs",
}


def rust(candidate, part):
    """The Rust candidates run in native/rust (Cargo.lock pins them): the inputs go to it as PNM files with their
    parameters, the results come back as files and lines, and its own value and mem lines are passed on."""
    import subprocess
    import tempfile

    here = os.path.join(os.path.dirname(os.path.abspath(__file__)), "rust")
    subprocess.run(["cargo", "build", "--release", "--locked", "--quiet"], cwd=here, check=True, stdout=sys.stderr)
    mode = RUST[(candidate, part)]
    cs = part_cases(part)
    with tempfile.TemporaryDirectory() as d:
        for n, c in enumerate(cs):
            if mode == "warp-imageproc":
                m, q, w, h = p_warp(c)
                with open(os.path.join(d, f"{n}.args"), "w", encoding="utf-8") as f:
                    f.write(" ".join(str(float(v)) for v in [*q.ravel(), w, h]))
            elif mode == "skew-leptonica-rs":
                m = gray(c)
            else:
                m = c["pixels"]
            Image.fromarray(m).save(os.path.join(d, f"{n}.pnm"), "PPM")
        out = subprocess.run([os.path.join(here, "target", "release", "scan-parts"), mode, d], check=True, capture_output=True, text=True, env=os.environ).stdout
        passed = 0
        for n, c in enumerate(cs):
            lines = [x.split() for x in out.splitlines() if x.startswith(f"result {n} ")]
            try:
                if mode == "page-aktujo":
                    r = lines[0][2:]
                    res = (False, []) if r[0] == "none" else (True, [(float(r[k]), float(r[k + 1])) for k in range(1, 9, 2)])
                    passed += bool(ok_page(res, c))
                elif mode == "skew-leptonica-rs":
                    r = lines[0]
                    passed += bool(ok_skew(float(r[3]) if r[2] == "ok" else float("nan"), c))
                elif mode == "skew-aktujo":
                    # Its angle is positive when the lines fall to the right (aktujo-scan 0.4.1 skew.rs), the opposite
                    # of the Gear's.
                    passed += bool(ok_skew(-float(lines[0][2]), c))
                else:
                    passed += bool(image_ok(np.array(Image.open(os.path.join(d, f"{n}.out.ppm")).convert("RGB")), c, 0 if mode == "median-imageproc" else 4))
            except (IndexError, OSError, ValueError) as e:
                print(f"{c['note']}: {e}", file=sys.stderr)
    print(f"cases {passed}/{len(cs)}")
    print("\n".join(x for x in out.splitlines() if x.startswith(("value ", "mem "))))


def scanic(detector):
    """scanic 1.8.0 runs in Node.js (native/scanic, versions pinned by package-lock.json and installed by npm ci); the
    photos go to it as PPM files, the corners come back as lines, its own value and mem lines are passed on."""
    import subprocess
    import tempfile

    here = os.path.join(os.path.dirname(os.path.abspath(__file__)), "scanic")
    subprocess.run(["npm", "ci", "--ignore-scripts", "--no-audit", "--no-fund", "--silent"], cwd=here, check=True, stdout=sys.stderr)
    cs = part_cases("页面边缘检测")
    with tempfile.TemporaryDirectory() as d:
        for n, c in enumerate(cs):
            Image.fromarray(c["pixels"]).save(os.path.join(d, f"{n}.ppm"), "PPM")
        out = subprocess.run(["node", "--expose-gc", "scan_page.mjs", detector, d], cwd=here, check=True, capture_output=True, text=True, env=os.environ).stdout
    passed = 0
    for n, c in enumerate(cs):
        r = next((x.split() for x in out.splitlines() if x.startswith(f"result {n} ")), None)
        if r is None:
            continue
        res = (False, []) if r[2] == "none" else (True, [(float(r[k]), float(r[k + 1])) for k in range(3, 11, 2)])
        passed += bool(ok_page(res, c))
    print(f"cases {passed}/{len(cs)}")
    print("\n".join(x for x in out.splitlines() if x.startswith(("value ", "mem "))))


def bench(candidate, part):
    prepare, ok, cands = PARTS[part]
    run = cands[candidate]
    cs = part_cases(part)
    ins = [prepare(c) for c in cs]
    passed = 0
    for c, x in zip(cs, ins):
        try:
            passed += bool(ok(run(x), c))
        except Exception as e:  # noqa: BLE001 # a candidate that cannot run a case fails it
            print(f"{c['note']}: {e}", file=sys.stderr)
    print(f"cases {passed}/{len(cs)}")
    if os.environ.get("GEARBENCH_MEM") == "1":
        tracemalloc.start()
        before = tracemalloc.get_traced_memory()[0]
        for x in ins:
            run(x)
        print(f"mem {tracemalloc.get_traced_memory()[0] - before}")
        tracemalloc.stop()
    # Allocations are traced in a pass of their own, as tracing slows every allocation down: the peak of the traced
    # memory over a pass, per value (numpy 2.5.5 reports its buffers to tracemalloc).
    tracemalloc.start()
    tracemalloc.reset_peak()
    for x in ins:
        run(x)
    alloc = tracemalloc.get_traced_memory()[1] // len(ins)
    tracemalloc.stop()
    for _ in range(int(os.environ.get("GEARBENCH_COUNT", "5"))):
        w0, c0 = time.perf_counter_ns(), time.process_time_ns()
        for x in ins:
            run(x)
        w1, c1 = time.perf_counter_ns(), time.process_time_ns()
        n = len(ins)
        print(f"value {(w1 - w0) // n} {(c1 - c0) // n} {alloc}")


def main():
    if sys.argv[1] == "export":
        export(os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "tests"), sys.argv[2])
        return
    if len(sys.argv) != 3:
        sys.exit("usage: scan_parts.py export <dir> | <candidate> <part>")
    if sys.argv[1] in ("scanic", "scanic-ml") and sys.argv[2] == "页面边缘检测":
        scanic("ml" if sys.argv[1] == "scanic-ml" else "classical")
        return
    if (sys.argv[1], sys.argv[2]) in RUST:
        rust(sys.argv[1], sys.argv[2])
        return
    if sys.argv[1] == "Leptonica":
        leptonica(sys.argv[2])
        return
    bench(sys.argv[1], sys.argv[2])


if __name__ == "__main__":
    main()
