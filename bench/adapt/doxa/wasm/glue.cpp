// The exports of doxa.wasm for the bench's doxa@wasm candidate (bench/adapt/doxa): doxa 0.9.9's Otsu, Sauvola and
// Wolf on a gray page, as doxapy 0.9.9 runs them natively (bench/native/scan_parts.py).
#include <cstdint>
#include <cstdlib>

#include "Otsu.hpp"
#include "Sauvola.hpp"
#include "Wolf.hpp"

extern "C" {

void *dx_alloc(size_t n) { return std::malloc(n); }
void dx_free(void *p) { std::free(p); }

// dx_binarize writes the binary page of w by h gray bytes to out: method 0 Otsu, 1 Sauvola, 2 Wolf, with window and
// k for the last two.
int dx_binarize(int method, uint8_t *gray, int w, int h, int window, double k, uint8_t *out) {
    Doxa::Image in = Doxa::Image::Reference(w, h, gray);
    Doxa::Image bin = Doxa::Image::Reference(w, h, out);
    Doxa::Parameters p;
    p.Set("window", window);
    p.Set("k", k);
    switch (method) {
    case 0: {
        Doxa::Otsu a;
        a.Initialize(in);
        a.ToBinary(bin, p);
        break;
    }
    case 1: {
        Doxa::Sauvola a;
        a.Initialize(in);
        a.ToBinary(bin, p);
        break;
    }
    case 2: {
        Doxa::Wolf a;
        a.Initialize(in);
        a.ToBinary(bin, p);
        break;
    }
    default:
        return 1;
    }
    return 0;
}
}
