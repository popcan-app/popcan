# speech

Measures speech models on codes read out over a telephone. Nothing here ships: the models, the sounds and the Python packages stay outside the repository, in a folder of your choice. The results and what follows from them are in [docs/SPEECH.md](../../docs/SPEECH.md).

- `record.py` makes the recordings from made-up codes with the voices of macOS `say` and of Piper: an opening sentence, the code (with commas, fast or in two groups), for about 70% of them a second reading, a goodbye. Each goes through 300 to 3400 Hz, 8 kHz and G.711 (A-law or µ-law): `clean`, `noisy` (15 dB over the noise, about 1% of 20 ms packets lost) or `bad` (8 dB, about 5% lost, in bursts). A lost packet is silence. The same seed gives the same codes, sentences and losses.
- `recognise.py` runs one engine over one language in a process of its own, in chunks of 100 ms where the engine takes a stream, and writes the words, the CPU time and the peak memory. It gives an engine one or two threads.
- `run.sh <folder> [limit] [regexp of name.language]` runs them all.
- `go run ./scripts/speech [-misses] <folder>/results/*.jsonl` reads the codes with `internal/spokencode` and prints the table. `-misses` lists what was read wrong and how each voice did.

The folder has `vosk/`, `sherpa/`, `ggml/` and `tts/` with the unpacked models named in `docs/SPEECH.md`, and three Python environments made with `uv`: `venv/e` (`vosk` 0.3.44, `sherpa-onnx` 2.0.4, `numpy`), `venv/w` (`pywhispercpp` 1.5.1, `numpy`) and `venv/tts` (`sherpa-onnx` 1.12.40, `numpy`; later versions have no phonemes for Piper). `ffmpeg` is needed too. Only model formats that hold weights are loaded (Kaldi, ONNX, GGML), never a pickle.

CPU time counts, not the clock: the clock says little on a computer that does other things as well.
