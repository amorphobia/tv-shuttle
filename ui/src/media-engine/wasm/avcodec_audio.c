// SPDX-License-Identifier: GPL-3.0-or-later
// TV Shuttle audio stream adapter. One parser, codec and PCM arena per stream.
#include <emscripten/emscripten.h>
#include <libavcodec/avcodec.h>
#include <libavutil/opt.h>
#include <libavutil/samplefmt.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

// Standalone Emscripten 3.1.64 does not link musl's timezone database.
// Its time_impl.h requests a zone name and offsets. The WASM sandbox uses UTC.
__attribute__((weak))
void __secs_to_zone(long long seconds, int local, int *dst, long *offset,
                    long *alternate, const char **zone) {
    (void)seconds;
    (void)local;
    if (zone) *zone = "UTC";
    if (alternate) *alternate = 0;
    if (offset) *offset = 0;
    if (dst) *dst = 0;
}

enum { BLOCK = 65536, PCM_LIMIT = 8 * 1024 * 1024 };

// A record of five wasm32 words, borrowed until the next feed or close.
typedef struct {
    float *data;
    uint32_t length, frequency, width, preroll;
} AudioBlock;

typedef struct {
    AVCodecContext *codec;
    AVCodecParserContext *split;
    AVPacket *packet;
    AVFrame *decoded;
    int64_t offset;
    size_t reserved;
    AudioBlock block;
    uint8_t input[BLOCK + AV_INPUT_BUFFER_PADDING_SIZE];
} AudioStream;

EMSCRIPTEN_KEEPALIVE
void shuttle_close(AudioStream *stream) {
    if (!stream) return;
    av_frame_free(&stream->decoded);
    av_packet_free(&stream->packet);
    avcodec_free_context(&stream->codec);
    if (stream->split) av_parser_close(stream->split);
    free(stream->block.data);
    free(stream);
}

EMSCRIPTEN_KEEPALIVE
AudioStream *shuttle_open(int format, int stereo) {
    static const enum AVCodecID ids[] = {
        AV_CODEC_ID_AC3, AV_CODEC_ID_EAC3, AV_CODEC_ID_MP2, AV_CODEC_ID_MP3, AV_CODEC_ID_AAC
    };
    if ((unsigned)format >= sizeof ids / sizeof *ids) return NULL;
    const AVCodec *codec = avcodec_find_decoder(ids[format]);
    if (!codec) return NULL;

    AudioStream *stream = calloc(1, sizeof *stream);
    if (!stream) return NULL;
    stream->decoded = av_frame_alloc();
    stream->packet = av_packet_alloc();
    stream->codec = avcodec_alloc_context3(codec);
    stream->split = av_parser_init(codec->id);
    if (!stream->decoded || !stream->packet || !stream->codec || !stream->split) goto fail;
    if (stereo && (codec->id == AV_CODEC_ID_EAC3 || codec->id == AV_CODEC_ID_AC3)) {
        if (av_opt_set(stream->codec, "downmix", "stereo", AV_OPT_SEARCH_CHILDREN) < 0) goto fail;
    }
    if (avcodec_open2(stream->codec, codec, NULL) == 0) return stream;
fail:
    shuttle_close(stream);
    return NULL;
}

EMSCRIPTEN_KEEPALIVE
uint8_t *shuttle_input(AudioStream *stream) {
    return stream->input;
}

static int append_pcm(AudioStream *stream, int earlier) {
    const AVFrame *frame = stream->decoded;
    const int planes = frame->ch_layout.nb_channels;
    const int count = frame->nb_samples;
    if (planes < 1 || frame->sample_rate < 1 || count <= 0) return 0;
    const unsigned width = planes > 6 ? 6 : planes;
    AudioBlock *b = &stream->block;
    if (b->length && (b->frequency != (unsigned)frame->sample_rate || width != b->width))
        return 0; // A record cannot describe two different sample layouts.
    if ((unsigned)count > PCM_LIMIT / width - b->length) return -1;
    size_t needed = (b->length + count) * width;
    if (stream->reserved < needed) {
        size_t size = needed + needed / 2;
        if (size > PCM_LIMIT) size = PCM_LIMIT;
        float *expanded = realloc(b->data, size * sizeof(float));
        if (!expanded) return -1;
        b->data = expanded;
        stream->reserved = size;
    }
    const enum AVSampleFormat packed = av_get_packed_sample_fmt(frame->format);
    const int planar = av_sample_fmt_is_planar(frame->format);
    const int step = planar ? 1 : planes;
    for (unsigned ch = 0; ch < width; ++ch) {
        const void *samples = frame->extended_data[planar ? ch : 0];
        float *dest = b->data + width * b->length + ch;
        int index = planar ? 0 : (int)ch;
        for (int i = 0; i < count; ++i, index += step) {
            float x;
            switch (packed) {
            case AV_SAMPLE_FMT_FLT: x = ((const float *)samples)[index]; break;
            case AV_SAMPLE_FMT_S16: x = ((const int16_t *)samples)[index] / 32768.f; break;
            case AV_SAMPLE_FMT_S32: x = ((const int32_t *)samples)[index] / 2147483648.f; break;
            default: return -1;
            }
            dest[i * width] = x;
        }
    }
    b->frequency = frame->sample_rate;
    b->width = width;
    b->length += count;
    if (earlier) b->preroll += count;
    return 0;
}

static int receive(AudioStream *s, int earlier) {
    while (avcodec_receive_frame(s->codec, s->decoded) == 0) {
        const int status = append_pcm(s, earlier);
        av_frame_unref(s->decoded);
        if (status) return status;
    }
    return 0;
}

// The parser owns unfinished access units. Absolute offsets distinguish output
// from a previous input chunk even when a fresh call consumes zero bytes.
EMSCRIPTEN_KEEPALIVE
AudioBlock *shuttle_feed(AudioStream *s, unsigned bytes) {
    if (bytes > BLOCK) return NULL;
    const int64_t origin = s->offset;
    s->block.length = s->block.preroll = 0;
    memset(s->input + bytes, 0, AV_INPUT_BUFFER_PADDING_SIZE);
    int remaining = (int)bytes;
    unsigned stalled = 0;
    do {
        uint8_t *unit = NULL;
        int size = 0;
        int used = av_parser_parse2(s->split, s->codec, &unit, &size,
                                    s->input + (bytes - remaining), remaining,
                                    AV_NOPTS_VALUE, AV_NOPTS_VALUE, s->offset);
        if (used < 0 || used > remaining) return NULL;
        s->offset += used;
        remaining -= used;
        if (size > 0) {
            // Make a padded packet independent of the parser's scratch buffer.
            if (av_new_packet(s->packet, size) < 0) return NULL;
            memcpy(s->packet->data, unit, size);
            int rc = avcodec_send_packet(s->codec, s->packet);
            av_packet_unref(s->packet);
            if (rc == 0 && receive(s, s->split->frame_offset < origin)) return NULL;
        }
        if (used) stalled = 0;
        else if (!size || ++stalled > 16) break;
    } while (remaining || !bytes);
    if (!bytes && avcodec_send_packet(s->codec, NULL) >= 0 && receive(s, 1)) return NULL;
    return &s->block;
}
