/* scan_lept MODE OUTDIR FILE... runs Leptonica 1.87.0 on PNM files for the bench (bench/native/scan_parts.py):
 * deskew prints "result <i> <angle> <confidence>" per file from pixFindSkewSweepAndSearch over ±45° (reductions 2
 * and 1: its defaults 4 and 2 miss the 0.1° of the cases on their 420-pixel pages; steps of 1° then down to 0.01°)
 * on the page made 1 bit at its default threshold 160; shadow
 * writes OUTDIR/<i>.pnm from pixBackgroundNorm with its default tiles and thresholds and the background made 255.
 * Then it runs all files GEARBENCH_COUNT times and prints "value <ns> <cpu-ns> <B>" per run, per file, the bytes
 * being those of the pix buffers it allocated (setPixMemoryManager), and with GEARBENCH_MEM=1 "mem <bytes>", what
 * glibc's mallinfo2 counts in use after a run above before it (devkit v0.17.0 gearbench, bench/native.yaml). */
#include <allheaders.h>
#include <malloc.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

static long long allocated;

static void *counting_alloc(size_t n) {
    void *p = malloc(n);
    allocated += (long long)malloc_usable_size(p);
    return p;
}

static long long ns(clockid_t c) {
    struct timespec t;
    clock_gettime(c, &t);
    return (long long)t.tv_sec * 1000000000LL + t.tv_nsec;
}

static int run(const char *mode, PIX *pix, const char *out, int i) {
    if (strcmp(mode, "deskew") == 0) {
        PIX *g = pixConvertTo8(pix, 0);
        PIX *b = pixConvertTo1(g, 160);
        l_float32 angle = 0, conf = 0;
        l_int32 err = pixFindSkewSweepAndSearch(b, &angle, &conf, 2, 1, 45.0, 1.0, 0.01f);
        if (out)
            printf("result %d %s %.4f %.4f\n", i, err ? "none" : "ok", angle, conf);
        pixDestroy(&g);
        pixDestroy(&b);
        return 0;
    }
    PIX *rgb = pixConvertTo32(pix);
    PIX *d = pixBackgroundNorm(rgb, NULL, NULL, 10, 15, 60, 40, 255, 2, 1);
    if (!d)
        return 1;
    if (out) {
        char path[4096];
        snprintf(path, sizeof path, "%s/%d.pnm", out, i);
        pixWrite(path, d, IFF_PNM);
    }
    pixDestroy(&rgb);
    pixDestroy(&d);
    return 0;
}

int main(int argc, char **argv) {
    if (argc < 4)
        return 2;
    setLeptDebugOK(0);
    setPixMemoryManager(counting_alloc, free);
    const char *mode = argv[1], *outdir = argv[2];
    int n = argc - 3;
    PIX **pix = calloc((size_t)n, sizeof *pix);
    for (int i = 0; i < n; i++)
        if (!(pix[i] = pixRead(argv[3 + i])))
            return 1;
    for (int i = 0; i < n; i++)
        if (run(mode, pix[i], outdir, i))
            return 1;
    const char *m = getenv("GEARBENCH_MEM");
    if (m && strcmp(m, "1") == 0) {
        size_t before = mallinfo2().uordblks;
        for (int i = 0; i < n; i++)
            run(mode, pix[i], NULL, i);
        printf("mem %lld\n", (long long)mallinfo2().uordblks - (long long)before);
    }
    const char *c = getenv("GEARBENCH_COUNT");
    int count = c ? atoi(c) : 5;
    for (int k = 0; k < count; k++) {
        allocated = 0;
        long long w0 = ns(CLOCK_MONOTONIC), c0 = ns(CLOCK_PROCESS_CPUTIME_ID);
        for (int i = 0; i < n; i++)
            run(mode, pix[i], NULL, i);
        long long w1 = ns(CLOCK_MONOTONIC), c1 = ns(CLOCK_PROCESS_CPUTIME_ID);
        printf("value %lld %lld %lld\n", (w1 - w0) / n, (c1 - c0) / n, allocated / n);
    }
    return 0;
}
