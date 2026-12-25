# audio

Pure helpers for telephone audio: G.711 µ-law and A-law tables, mixing, tones, waveform peaks and a WAV writer and reader. No I/O beyond the `io` interfaces it is handed, no clock, no package state other than the tables.

## Guarantees

- **G.711.** `Decode`, `Encode` and `Convert` follow ITU-T G.711; `Convert` between µ-law and A-law goes through linear PCM and is the identity when both codecs match. Output length equals input length.
- **Mix.** Sums two PCM16 buffers with saturation, never wrapping; the shorter one is treated as silence.
- **Tone.** Returns a sine of the given frequency and amplitude, continuing from the given phase so consecutive frames have no clicks.
- **Peaks.** `NewPeaks(bars)` spreads at most `MaxPeaks` (512) bars over whatever was added, never more bars than samples; each bar is the largest absolute sample of its slice, as a fraction of full scale from 0 to 1. Memory is fixed at construction.
- **WAV.** `NewWAV` writes PCM16 8 kHz mono and `NewStereoWAV` two channels; `Write` refuses past `maxSamples` with `ErrTooLong` and keeps what fits; `Close` fills in the header sizes. `ReadWAV` accepts only that format, refuses anything longer than its cap and never panics on hostile input (it has a fuzz target).
- **Sound.** `Open` reads a file of either kind piece by piece, one channel at a time, believes the size of the file over its header, and gives a stereo file as one mixed channel (`Mono`) for a player (`FuzzOpen`).
- **Speech.** `Speech` says where somebody may be speaking from the loudness of 20 ms frames: over the line's own noise, longer than a click and less even than a tone or a hiss. It is a filter, not a recogniser: music and a rustling microphone pass as speech, and a short word said evenly and quietly, or a voice in strong noise, may not.
- **Decoding speech from a model.** `DecodeWAV` reads a RIFF PCM16 file of 8–48 kHz with one or two channels (mixed to one), skips chunks it does not know, refuses anything past `maxSamples` and never panics (`FuzzDecodeWAV`). `Resample` changes the rate by linear interpolation, averaging when it lowers it.
