// SPDX-License-Identifier: GPL-3.0-or-later
// Streaming waveform-similarity overlap/add for interleaved audio.
// Two half-grains are retained: one for synthesis and one as a search reference.
// A single alignment decision keeps every channel on the same sample clock.
#include <emscripten/emscripten.h>
#include <math.h>
#include <stdlib.h>
#include <string.h>

typedef struct {
    double tempo, next, position;
    int filled, capacity, stride, hop, radius, blending;
    float *queue;
    float history[];
} Splicer;

EMSCRIPTEN_KEEPALIVE
Splicer *wsola_create(int hz, int width) {
    if (width < 1 || width > 6 || hz < 4000 || hz > 192000) return NULL;
    int hop = (hz + 50) / 100;
    Splicer *p = calloc(1, sizeof *p + hop * width * sizeof(float));
    if (p) {
        p->tempo = 1.;
        p->stride = width;
        p->hop = hop;
        p->radius = hop / 2;
    }
    return p;
}

EMSCRIPTEN_KEEPALIVE
void wsola_set_ratio(Splicer *p, double ratio) {
    if (isfinite(ratio)) p->tempo = fmin(2., fmax(.5, ratio));
}

EMSCRIPTEN_KEEPALIVE
double wsola_position(const Splicer *p) {
    return p->position;
}

EMSCRIPTEN_KEEPALIVE
void wsola_reset(Splicer *p) {
    p->filled = p->blending = 0;
    p->next = p->position = 0.;
}

EMSCRIPTEN_KEEPALIVE
void wsola_destroy(Splicer *p) {
    if (p) free(p->queue);
    free(p);
}

// Minimize relative waveform error. Coarse samples on the loudest channel
// reject distant candidates, then refine to single-sample resolution.
static int align_grain(const Splicer *p, int nominal) {
    if (!p->blending) return nominal;
    int channel = 0;
    float loudest = 0;
    for (int k = 0; k < p->stride; k++) {
        float power = 0;
        for (int i = 0; i < p->hop; i += 3) {
            float x = p->history[i * p->stride + k];
            power += x * x;
        }
        if (power > loudest) { channel = k; loudest = power; }
    }
    if (loudest < 1e-9f) return nominal;

    int best = nominal;
    for (int pass = 0; pass != 2; ++pass) {
        int range = pass ? 4 : p->radius;
        int low = best > range ? best - range : 0;
        int high = best + range;
        if (high > nominal + p->radius) high = nominal + p->radius;
        float cost = INFINITY;
        for (int at = low; at <= high; at += pass ? 1 : 4) {
            const float *other = p->queue + at * p->stride;
            float diff = 0, norm = 1e-12f;
            for (int i = 0; i < p->hop; i += pass ? 1 : 5) {
                int j = i * p->stride + channel;
                float a = p->history[j], b = other[j];
                diff += (a - b) * (a - b);
                norm += a * a + b * b;
            }
            float distance = (float)(at - nominal) / p->radius;
            float score = diff / norm + .001f * distance * distance;
            if (score < cost) { cost = score; best = at; }
        }
    }
    return best;
}

static void splice(const Splicer *p, float *dst, const float *src, int n) {
    int channels = p->stride;
    if (!p->blending) {
        memcpy(dst, src, n * channels * sizeof(float));
        return;
    }
    for (int i = 0; i < n; ++i) {
        float t = (float)(i + 1) / n;
        float gain = t * t * (3.f - 2.f * t);
        for (int j = i * channels; j < (i + 1) * channels; ++j)
            dst[j] = p->history[j] + gain * (src[j] - p->history[j]);
    }
}

EMSCRIPTEN_KEEPALIVE
int wsola_process(Splicer *p, const float *src, int n, float *dst, int room) {
    const int channels = p->stride;
    if (room < 0 || n < 0 || n > (1 << 22) - p->filled) return -1;
    if (p->tempo == 1. && !p->filled && !p->blending && n <= room) {
        memcpy(dst, src, n * channels * sizeof(float));
        p->position += n;
        return n;
    }
    if (p->capacity < p->filled + n) {
        int target = p->filled + n + p->hop * 4;
        float *expanded = realloc(p->queue, target * channels * sizeof(float));
        if (!expanded) return -1;
        p->queue = expanded;
        p->capacity = target;
    }
    if (n) memcpy(p->queue + p->filled * channels, src, n * channels * sizeof(float));
    p->filled += n;

    int produced = 0;
    while (room - produced >= p->hop) {
        int nominal = (int)p->next;
        if (nominal + p->hop * 2 + p->radius > p->filled) break;
        const float *grain = p->queue + align_grain(p, nominal) * channels;
        splice(p, dst + produced * channels, grain, p->hop);
        memcpy(p->history, grain + p->hop * channels, p->hop * channels * sizeof(float));
        p->blending = 1;
        produced += p->hop;
        p->position += p->hop * p->tempo;
        p->next += p->hop * p->tempo;
    }
    int skip = (int)p->next - p->radius;
    if (skip > 0) {
        p->next -= skip;
        p->filled -= skip;
        memmove(p->queue, p->queue + channels * skip, p->filled * channels * sizeof(float));
    }
    return produced;
}
