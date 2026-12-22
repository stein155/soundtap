// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors
//
// A hard sync that resumes the sound with less than the fade's 10 ms left of a buffer must
// go on fading it in over the next buffer, not jump to full level there (patch 0003).
// Drives snapclient's Stream directly: a chunk of a constant level falls due 45 ms into
// the first 50 ms buffer, as when a follower is early, so the sync writes 45 ms of silence
// and resumes with 5 ms of sound. No step between two frames may be larger than the
// fade's own.

#include "client/stream.hpp"
#include "client/time_provider.hpp"

#include <cstdio>
#include <cstdlib>
#include <memory>
#include <vector>

int main()
{
    constexpr int16_t kLevel = 16000;
    constexpr uint32_t kFrames = 2400; // the file player's 50 ms
    constexpr int kFadeStep = kLevel / 480 + 1;
    SampleFormat format(48000, 16, 2);
    Stream stream(format, format);
    stream.setBufferLen(1000);

    auto chunk = std::make_unique<msg::PcmChunk>(format, 200);
    auto* samples = reinterpret_cast<int16_t*>(chunk->payload);
    for (uint32_t i = 0; i < chunk->payloadSize / sizeof(int16_t); ++i)
        samples[i] = kLevel;
    auto due = std::chrono::duration_cast<std::chrono::microseconds>(
                   (TimeProvider::serverNow() - std::chrono::milliseconds(1000) + std::chrono::milliseconds(45)).time_since_epoch())
                   .count();
    chunk->timestamp = tv(static_cast<int32_t>(due / 1000000), static_cast<int32_t>(due % 1000000));
    stream.addChunk(std::move(chunk));

    std::vector<int16_t> out(3 * kFrames * format.channels());
    for (uint32_t call = 0; call < 3; ++call)
        stream.getPlayerChunk(out.data() + call * kFrames * format.channels(), chronos::usec(0), kFrames);

    int worst = 0;
    uint32_t at = 0;
    for (uint32_t i = 1; i < 3 * kFrames; ++i)
    {
        int step = std::abs(out[i * format.channels()] - out[(i - 1) * format.channels()]);
        if (step > worst)
        {
            worst = step;
            at = i;
        }
    }
    bool ok = (worst <= kFadeStep) && (out[(3 * kFrames - 1) * format.channels()] == kLevel);
    std::printf("fade-in across buffers: largest step %d at frame %u (the fade steps %d, a jump %d): %s\n", worst, at, kFadeStep, kLevel,
                ok ? "ok" : "FAIL");
    return ok ? 0 : 1;
}
