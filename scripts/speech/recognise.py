import argparse
import json
import pathlib
import resource
import subprocess
import sys
import time

import numpy as np

CHUNK = 0.1


def cpu():
    u = resource.getrusage(resource.RUSAGE_SELF)
    return u.ru_utime + u.ru_stime


def peak():
    kept = resource.getrusage(resource.RUSAGE_SELF).ru_maxrss
    return kept / (1 << 20) if sys.platform == "darwin" else kept / 1024


def resample(pcm, rate):
    if rate == 8000:
        return pcm
    return subprocess.run(["ffmpeg", "-v", "error", "-f", "s16le", "-ar", "8000", "-ac", "1", "-i", "-",
                           "-f", "s16le", "-ar", str(rate), "-"], input=pcm, stdout=subprocess.PIPE, check=True).stdout


def joined(tokens, starts, confs=None):
    words = []
    for i, (token, start) in enumerate(zip(tokens, starts)):
        fresh = token[:1] in (" ", "▁") or not words
        text = token.lstrip(" ▁")
        if fresh:
            words.append({"text": "", "start": start, "end": start, "conf": 1.0})
        words[-1]["text"] += text
        words[-1]["end"] = start + 0.1
        if confs:
            words[-1]["conf"] = min(words[-1]["conf"], confs[i])
    return [w for w in words if w["text"]]


class Vosk:
    rate = 16000
    streams = True

    def __init__(self, folder, lang, digits):
        import vosk

        vosk.SetLogLevel(-1)
        self.vosk = vosk
        self.model = vosk.Model(str(folder))
        self.grammar = json.dumps(digits + ["[unk]"], ensure_ascii=False) if digits else None

    def begin(self):
        self.r = self.vosk.KaldiRecognizer(self.model, self.rate, *([self.grammar] if self.grammar else []))
        self.r.SetWords(True)
        self.words = []

    def feed(self, pcm):
        if self.r.AcceptWaveform(pcm):
            self.keep(self.r.Result())
            return self.text()
        return self.text() + " " + json.loads(self.r.PartialResult())["partial"]

    def keep(self, result):
        for w in json.loads(result).get("result", []):
            self.words.append({"text": w["word"], "start": w["start"], "end": w["end"], "conf": w["conf"]})

    def text(self):
        return " ".join(w["text"] for w in self.words)

    def end(self):
        self.keep(self.r.FinalResult())
        return self.words


class Online:
    streams = True

    def __init__(self, folder, lang, digits):
        import sherpa_onnx

        tokens = str(folder / "tokens.txt")
        make = sherpa_onnx.OnlineRecognizer
        if "t-one" in folder.name:
            self.rate = 8000
            self.r = make.from_t_one_ctc(tokens=tokens, model=str(folder / "model.onnx"), num_threads=2)
            return
        self.rate = 16000
        part = lambda name: str(sorted(folder.glob(f"{name}*.onnx"))[0])
        self.r = make.from_transducer(tokens=tokens, encoder=part("encoder"), decoder=part("decoder"),
                                      joiner=part("joiner"), num_threads=2)

    def begin(self):
        self.s = self.r.create_stream()

    def feed(self, pcm):
        self.s.accept_waveform(self.rate, np.frombuffer(pcm, dtype="<i2").astype(np.float32) / 32768)
        while self.r.is_ready(self.s):
            self.r.decode_stream(self.s)
        return self.r.get_result(self.s)

    def end(self):
        self.feed(bytes(self.rate * 2))
        self.s.input_finished()
        while self.r.is_ready(self.s):
            self.r.decode_stream(self.s)
        return joined(self.r.tokens(self.s), self.r.timestamps(self.s))


class Offline:
    rate = 16000
    streams = False

    def __init__(self, folder, lang, digits):
        import sherpa_onnx

        make = sherpa_onnx.OfflineRecognizer
        if "whisper" in folder.name:
            size = folder.name.rsplit("-", 1)[1]
            self.r = make.from_whisper(encoder=str(folder / f"{size}-encoder.int8.onnx"),
                                       decoder=str(folder / f"{size}-decoder.int8.onnx"),
                                       tokens=str(folder / f"{size}-tokens.txt"), language=lang, num_threads=2)
            return
        self.r = make.from_nemo_ctc(model=str(folder / "model.int8.onnx"), tokens=str(folder / "tokens.txt"), num_threads=2)

    def whole(self, pcm):
        s = self.r.create_stream()
        s.accept_waveform(self.rate, np.frombuffer(pcm, dtype="<i2").astype(np.float32) / 32768)
        self.r.decode_stream(s)
        if s.result.timestamps:
            return joined(s.result.tokens, s.result.timestamps)
        return [{"text": t, "start": 0, "end": 0, "conf": 1.0} for t in s.result.text.split()]


class WhisperCpp:
    rate = 16000
    streams = False

    def __init__(self, file, lang, digits):
        from pywhispercpp.model import ContextParams, Model

        self.m = Model(str(file), context_params=ContextParams(use_gpu=False), redirect_whispercpp_logs_to=None, n_threads=2, language=lang, print_progress=False,
                       print_realtime=False, temperature_inc=0.0, initial_prompt=" ".join(digits))

    def whole(self, pcm):
        sound = np.frombuffer(pcm, dtype="<i2").astype(np.float32) / 32768
        return [{"text": t, "start": s.t0 / 100, "end": s.t1 / 100, "conf": 1.0}
                for s in self.m.transcribe(sound) for t in s.text.split()]


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--engine", choices=["vosk", "online", "offline", "whispercpp"], required=True)
    p.add_argument("--name", required=True)
    p.add_argument("--model", type=pathlib.Path, required=True)
    p.add_argument("--sounds", type=pathlib.Path, required=True)
    p.add_argument("--lang", required=True)
    p.add_argument("--grammar", default="")
    p.add_argument("--out", type=pathlib.Path, required=True)
    p.add_argument("--limit", type=int, default=0)
    a = p.parse_args()
    clips = [json.loads(line) for line in (a.sounds / a.lang / "clips.jsonl").read_text().splitlines()]
    clips = clips[: a.limit or None]
    base = peak()
    wall, used = time.monotonic(), cpu()
    engine = {"vosk": Vosk, "online": Online, "offline": Offline, "whispercpp": WhisperCpp}[a.engine](a.model, a.lang, a.grammar.split())
    load = {"loadWall": time.monotonic() - wall, "loadCpu": cpu() - used}
    rows = []
    for clip in clips:
        pcm = resample((a.sounds / clip["file"]).read_bytes(), engine.rate)
        used, wall = cpu(), time.monotonic()
        heard = []
        if engine.streams:
            engine.begin()
            step = int(engine.rate * CHUNK) * 2
            last = ""
            for at in range(0, len(pcm), step):
                before = time.monotonic()
                text = engine.feed(pcm[at : at + step]).strip()
                if text != last:
                    last = text
                    heard.append({"at": min(at + step, len(pcm)) / 2 / engine.rate, "took": time.monotonic() - before, "text": text})
            words = engine.end()
        else:
            words = engine.whole(pcm)
        rows.append({**clip, "engine": a.name, "words": words, "heard": heard, "cpu": cpu() - used, "wall": time.monotonic() - wall})
    a.out.mkdir(parents=True, exist_ok=True)
    head = {"engine": a.name, "lang": a.lang, **load, "baseMiB": base, "peakMiB": peak(),
            "diskMiB": sum(f.stat().st_size for f in [a.model, *a.model.rglob("*")] if f.is_file()) / (1 << 20)}
    (a.out / f"{a.name}.{a.lang}.jsonl").write_text(
        "".join(json.dumps(r, ensure_ascii=False) + "\n" for r in [{"run": head}, *rows]))
    print(json.dumps(head))


main()
