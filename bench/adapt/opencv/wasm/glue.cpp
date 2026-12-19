// The exports of opencv.wasm for the bench's OpenCV@wasm candidates (bench/adapt/opencv): the calls the native
// OpenCV candidates make in bench/native/scan_parts.py, on 8-bit RGBA or gray buffers the caller owns.
#include <cstdint>
#include <cstdlib>

#include <opencv2/core.hpp>
#include <opencv2/geometry/2d.hpp>
#include <opencv2/imgproc.hpp>

extern "C" {

void *cv_alloc(size_t n) { return std::malloc(n); }
void cv_free(void *p) { std::free(p); }

// cv_warp maps the quadrilateral q (eight floats: x, y of the top left, top right, bottom right, bottom left) of a
// w by h RGBA image onto an ow by oh rectangle written to out, bilinearly, white outside.
int cv_warp(uint8_t *rgba, int w, int h, const float *q, int ow, int oh, uint8_t *out) {
    cv::Mat src(h, w, CV_8UC4, rgba), dst(oh, ow, CV_8UC4, out);
    cv::Point2f from[4] = {{q[0], q[1]}, {q[2], q[3]}, {q[4], q[5]}, {q[6], q[7]}};
    cv::Point2f to[4] = {{0, 0}, {float(ow), 0}, {float(ow), float(oh)}, {0, float(oh)}};
    cv::warpPerspective(src, dst, cv::getPerspectiveTransform(from, to), dst.size(), cv::INTER_LINEAR,
                        cv::BORDER_CONSTANT, cv::Scalar(255, 255, 255, 255));
    return 0;
}

// cv_median filters a w by h RGBA image with medianBlur(3) into out.
int cv_median(uint8_t *rgba, int w, int h, uint8_t *out) {
    cv::Mat src(h, w, CV_8UC4, rgba), dst(h, w, CV_8UC4, out);
    cv::medianBlur(src, dst, 3);
    return 0;
}

// cv_enhance maps a w by h gray image into out: CLAHE (clip 2, 8 by 8 tiles) when clahe, otherwise the 1st and 99th
// percentiles stretched to 0 and 255 through a LUT.
int cv_enhance(uint8_t *gray, int w, int h, int clahe, uint8_t *out) {
    cv::Mat src(h, w, CV_8UC1, gray), dst(h, w, CV_8UC1, out);
    if (clahe) {
        cv::createCLAHE(2.0, cv::Size(8, 8))->apply(src, dst);
        return 0;
    }
    int hist[256] = {0};
    for (int i = 0; i < w * h; i++)
        hist[gray[i]]++;
    auto pct = [&](double p) {
        long need = long(p / 100 * w * h + 0.999999), acc = 0;
        for (int v = 0; v < 256; v++)
            if ((acc += hist[v]) >= need && acc > 0)
                return v;
        return 255;
    };
    int lo = pct(1), hi = pct(99);
    cv::Mat lut(1, 256, CV_8UC1);
    for (int v = 0; v < 256; v++)
        lut.at<uint8_t>(v) = cv::saturate_cast<uint8_t>(hi > lo ? (v - lo) * 255.0 / (hi - lo) : v);
    cv::LUT(src, lut, dst);
    return 0;
}

// cv_shadow normalises the background of a w by h RGBA image into out as the native recipe does: a closing by a
// square of win, a box blur of win, the image divided by it and scaled to 255.
int cv_shadow(uint8_t *rgba, int w, int h, int win, uint8_t *out) {
    cv::Mat src(h, w, CV_8UC4, rgba), dst(h, w, CV_8UC4, out), bg;
    cv::morphologyEx(src, bg, cv::MORPH_CLOSE, cv::getStructuringElement(cv::MORPH_RECT, cv::Size(win, win)));
    cv::blur(bg, bg, cv::Size(win, win));
    cv::divide(src, bg, dst, 255);
    return 0;
}
}
