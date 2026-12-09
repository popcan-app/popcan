# audio

Pure helpers for telephone audio: G.711 µ-law and A-law tables, mixing, tones, waveform peaks and a WAV writer and reader. No I/O beyond the `io` interfaces it is handed, no clock, no package state other than the tables.

## Guarantees

- **G.711.** `Decode`, `Encode` and `Convert` follow ITU-T G.711; `Convert` between µ-law and A-law goes through linear PCM and is the identity when both codecs match. Output length equals input length.
- **Mix.** Sums two PCM16 buffers with saturation, never wrapping; the shorter one is treated as silence.
- **Tone.** Returns a sine of the given frequency and amplitude, continuing from the given phase so consecutive frames have no clicks.
- **Peaks.** `NewPeaks(maxSamples, bars)` keeps at most `MaxPeaks` (512) bars and never more bars than samples; each bar is the largest absolute sample of its slice, as a fraction of full scale from 0 to 1. Memory is fixed at construction.
- **WAV.** `NewWAV` writes PCM16 8 kHz mono; `Write` refuses past `maxSamples` with `ErrTooLong` and keeps what fits; `Close` fills in the header sizes. `ReadWAV` accepts only that format, refuses anything longer than its cap and never panics on hostile input (it has a fuzz target).
