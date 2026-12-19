/* The exports of leptonica.wasm for the bench's Leptonica@wasm candidates (bench/adapt/leptonica): the same calls as
 * bench/native/leptonica/scan_lept.c makes natively. */
#include <allheaders.h>
#include <stdint.h>
#include <errno.h>
#include <stdio.h>
#include <stdlib.h>

/* wasi-libc (wasi-sdk 34) has no mkstemp, tmpfile or system; Leptonica's temporary files and external programs are
 * not reached from these exports, and these fail. */
int mkstemp(char *template) {
    (void)template;
    errno = ENOSYS;
    return -1;
}

FILE *tmpfile(void) {
    errno = ENOSYS;
    return NULL;
}

int system(const char *command) {
    (void)command;
    errno = ENOSYS;
    return -1;
}

void *lw_alloc(size_t n) { return malloc(n); }
void lw_free(void *p) { free(p); }

/* lw_deskew reads w by h gray bytes and writes the skew angle and confidence as two floats to out; it returns 0 when
 * the angle was found. */
int lw_deskew(const uint8_t *gray, int w, int h, float *out) {
    PIX *g = pixCreate(w, h, 8);
    l_uint32 *data = pixGetData(g);
    l_int32 wpl = pixGetWpl(g);
    for (int y = 0; y < h; y++) {
        l_uint32 *line = data + y * wpl;
        for (int x = 0; x < w; x++)
            SET_DATA_BYTE(line, x, gray[y * w + x]);
    }
    PIX *b = pixConvertTo1(g, 160);
    l_float32 angle = 0, conf = 0;
    l_int32 err = pixFindSkewSweepAndSearch(b, &angle, &conf, 2, 1, 45.0, 1.0, 0.01f);
    out[0] = angle;
    out[1] = conf;
    pixDestroy(&g);
    pixDestroy(&b);
    return err;
}

/* lw_median filters w by h RGBA bytes in place with pixMedianFilter over 3 by 3; it returns 0 on success. */
int lw_median(uint8_t *rgba, int w, int h) {
    PIX *p = pixCreate(w, h, 32);
    l_uint32 *data = pixGetData(p);
    l_int32 wpl = pixGetWpl(p);
    for (int y = 0; y < h; y++)
        for (int x = 0; x < w; x++) {
            const uint8_t *q = rgba + 4 * (y * w + x);
            composeRGBPixel(q[0], q[1], q[2], data + y * wpl + x);
        }
    PIX *d = pixMedianFilter(p, 3, 3);
    pixDestroy(&p);
    if (!d)
        return 1;
    data = pixGetData(d);
    wpl = pixGetWpl(d);
    for (int y = 0; y < h; y++)
        for (int x = 0; x < w; x++) {
            l_int32 r, g, bl;
            extractRGBValues(data[y * wpl + x], &r, &g, &bl);
            uint8_t *q = rgba + 4 * (y * w + x);
            q[0] = (uint8_t)r;
            q[1] = (uint8_t)g;
            q[2] = (uint8_t)bl;
        }
    pixDestroy(&d);
    return 0;
}

/* lw_shadow normalises the background of w by h RGBA bytes in place with pixBackgroundNorm (its default tiles and
 * thresholds, background 255); it returns 0 on success. */
int lw_shadow(uint8_t *rgba, int w, int h) {
    PIX *p = pixCreate(w, h, 32);
    l_uint32 *data = pixGetData(p);
    l_int32 wpl = pixGetWpl(p);
    for (int y = 0; y < h; y++)
        for (int x = 0; x < w; x++) {
            const uint8_t *q = rgba + 4 * (y * w + x);
            composeRGBPixel(q[0], q[1], q[2], data + y * wpl + x);
        }
    PIX *d = pixBackgroundNorm(p, NULL, NULL, 10, 15, 60, 40, 255, 2, 1);
    pixDestroy(&p);
    if (!d)
        return 1;
    data = pixGetData(d);
    wpl = pixGetWpl(d);
    for (int y = 0; y < h; y++)
        for (int x = 0; x < w; x++) {
            l_int32 r, g, bl;
            extractRGBValues(data[y * wpl + x], &r, &g, &bl);
            uint8_t *q = rgba + 4 * (y * w + x);
            q[0] = (uint8_t)r;
            q[1] = (uint8_t)g;
            q[2] = (uint8_t)bl;
        }
    pixDestroy(&d);
    return 0;
}
