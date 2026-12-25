import argparse
import json
import pathlib
import random
import subprocess

import numpy as np
import sherpa_onnx

RATE = 16000

LANGUAGES = {
    "en": {
        "digits": "zero one two three four five six seven eight nine",
        "intro": ["Your verification code is", "Hello. Here is the code you asked for."],
        "again": ["Again, your code is", "I repeat"],
        "outro": "Thank you, goodbye.",
        "say": ["Samantha (English (US))", "Daniel (English (UK))"],
        "piper": "en_US-ryan-medium",
        "swap": {"zero": "oh"},
        "double": "double",
    },
    "de": {
        "digits": "null eins zwei drei vier fünf sechs sieben acht neun",
        "intro": ["Ihr Bestätigungscode lautet", "Guten Tag. Hier ist Ihr Code."],
        "again": ["Ich wiederhole", "Noch einmal, Ihr Code lautet"],
        "outro": "Vielen Dank, auf Wiederhören.",
        "say": ["Anna (German (Germany))", "Reed (German (Germany))"],
        "piper": "de_DE-thorsten-medium",
        "swap": {"zwei": "zwo"},
    },
    "es": {
        "digits": "cero uno dos tres cuatro cinco seis siete ocho nueve",
        "intro": ["Su código de verificación es", "Hola. Este es su código."],
        "again": ["Repito", "De nuevo, su código es"],
        "outro": "Gracias, adiós.",
        "say": ["Mónica", "Paulina"],
        "piper": "es_ES-davefx-medium",
    },
    "fr": {
        "digits": "zéro un deux trois quatre cinq six sept huit neuf",
        "intro": ["Votre code de vérification est", "Bonjour. Voici votre code."],
        "again": ["Je répète", "Encore une fois, votre code est"],
        "outro": "Merci, au revoir.",
        "say": ["Thomas (French (France))", "Amélie"],
        "piper": "fr_FR-tom-medium",
    },
    "pl": {
        "digits": "zero jeden dwa trzy cztery pięć sześć siedem osiem dziewięć",
        "intro": ["Twój kod weryfikacyjny to", "Dzień dobry. Oto twój kod."],
        "again": ["Powtarzam", "Jeszcze raz, twój kod to"],
        "outro": "Dziękuję, do widzenia.",
        "say": ["Zosia"],
        "piper": "pl_PL-darkman-medium",
    },
    "ru": {
        "digits": "ноль один два три четыре пять шесть семь восемь девять",
        "intro": ["Ваш код подтверждения", "Здравствуйте. Вот ваш код."],
        "again": ["Повторяю", "Ещё раз, ваш код"],
        "outro": "Спасибо, до свидания.",
        "say": ["Milena (Russian (Russia))"],
        "piper": "ru_RU-denis-medium",
    },
    "uk": {
        "digits": "нуль один два три чотири п'ять шість сім вісім дев'ять",
        "intro": ["Ваш код підтвердження", "Добрий день. Ось ваш код."],
        "again": ["Повторюю", "Ще раз, ваш код"],
        "outro": "Дякую, до побачення.",
        "say": ["Lesya (Enhanced)"],
    },
}

CHANNELS = {
    "clean": {"snr": None, "loss": 0.0},
    "noisy": {"snr": 15, "loss": 0.01},
    "bad": {"snr": 8, "loss": 0.05},
}


def ffmpeg(data, *args):
    return subprocess.run(["ffmpeg", "-v", "error", *args], input=data, stdout=subprocess.PIPE, check=True).stdout


def trim(x):
    loud = np.flatnonzero(np.abs(x) > 0.01)
    return x[loud[0] : loud[-1] + 1] if len(loud) else x


class Voices:
    def __init__(self, lang, models, work):
        self.work = work
        self.lang = lang
        self.names = list(LANGUAGES[lang]["say"])
        self.kept = {}
        if "piper" not in LANGUAGES[lang]:
            return
        folder = models / f"vits-piper-{LANGUAGES[lang]['piper']}"
        model = next(folder.glob("*.onnx"))
        vits = sherpa_onnx.OfflineTtsVitsModelConfig(
            model=str(model), tokens=str(folder / "tokens.txt"), data_dir=str(folder / "espeak-ng-data")
        )
        self.piper = sherpa_onnx.OfflineTts(
            sherpa_onnx.OfflineTtsConfig(model=sherpa_onnx.OfflineTtsModelConfig(vits=vits, num_threads=2))
        )
        self.names.append("piper")

    def speak(self, name, text, speed):
        key = (name, text, speed)
        if key not in self.kept:
            self.kept[key] = trim(self.fresh(name, text, speed))
        return self.kept[key]

    def fresh(self, name, text, speed):
        if name == "piper":
            audio = self.piper.generate(text, speed=speed)
            raw = np.asarray(audio.samples, dtype=np.float32)
            raw = raw / max(1e-6, np.abs(raw).max()) * 0.7
            out = ffmpeg(raw.tobytes(), "-f", "f32le", "-ar", str(audio.sample_rate), "-ac", "1", "-i", "-",
                         "-f", "f32le", "-ar", str(RATE), "-")
            return np.frombuffer(out, dtype=np.float32)
        path = self.work / "say.wav"
        subprocess.run(["say", "-v", name, "-r", str(int(175 * speed)), "-o", str(path),
                        f"--data-format=LEI16@{RATE}", text], check=True)
        out = ffmpeg(b"", "-i", str(path), "-f", "f32le", "-ar", str(RATE), "-ac", "1", "-")
        return np.frombuffer(out, dtype=np.float32)


def words_of(lang, code, rng):
    spec = LANGUAGES[lang]
    names = spec["digits"].split()
    out, i = [], 0
    swap = rng.random() < 0.5
    double = "double" in spec and rng.random() < 0.5
    while i < len(code):
        name = names[int(code[i])]
        if double and i + 1 < len(code) and code[i + 1] == code[i]:
            out.append(f"{spec['double']} {name}")
            i += 2
            continue
        out.append(spec.get("swap", {}).get(name, name) if swap else name)
        i += 1
    return out


def written(words, style):
    if style == "fast":
        return " ".join(words)
    if style == "grouped":
        half = (len(words) + 1) // 2
        return " ".join(words[:half]) + ". " + " ".join(words[half:]) + "."
    return ", ".join(words) + "."


def telephone(x, channel, law, rng):
    x = x / max(1e-6, np.abs(x).max()) * 0.5
    narrow = np.frombuffer(
        ffmpeg(x.astype(np.float32).tobytes(), "-f", "f32le", "-ar", str(RATE), "-ac", "1", "-i", "-",
               "-af", "highpass=f=300:p=2,lowpass=f=3400:p=2", "-f", "f32le", "-ar", "8000", "-"),
        dtype=np.float32,
    ).copy()
    if channel["snr"] is not None:
        voiced = narrow[np.abs(narrow) > 0.01]
        level = np.sqrt(np.mean(voiced**2)) / 10 ** (channel["snr"] / 20)
        white = rng.standard_normal(len(narrow))
        brown = np.convolve(white, np.ones(8) / 8, "same")
        noise = white * 0.5 + brown * 1.5
        narrow = narrow + noise / np.sqrt(np.mean(noise**2)) * level
    pcm = (np.clip(narrow, -1, 1) * 32767).astype("<i2").tobytes()
    coded = bytearray(ffmpeg(pcm, "-f", "s16le", "-ar", "8000", "-ac", "1", "-i", "-", "-f", law, "-"))
    quiet = 0xD5 if law == "alaw" else 0xFF
    lost = False
    for at in range(0, len(coded), 160):
        lost = rng.random() < (0.3 if lost else channel["loss"])
        if lost:
            coded[at : at + 160] = bytes([quiet]) * len(coded[at : at + 160])
    return ffmpeg(bytes(coded), "-f", law, "-ar", "8000", "-ac", "1", "-i", "-", "-f", "s16le", "-ar", "8000", "-")


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--models", type=pathlib.Path, required=True)
    p.add_argument("--out", type=pathlib.Path, required=True)
    p.add_argument("--langs", default=",".join(LANGUAGES))
    p.add_argument("--count", type=int, default=60)
    p.add_argument("--seed", type=int, default=1)
    a = p.parse_args()
    for lang in a.langs.split(","):
        folder = a.out / lang
        folder.mkdir(parents=True, exist_ok=True)
        rng = random.Random(f"{lang}{a.seed}")
        noise = np.random.default_rng(rng.randrange(1 << 30))
        voices = Voices(lang, a.models, folder)
        spec = LANGUAGES[lang]
        rows = []
        for i in range(a.count):
            code = "".join(rng.choice("0123456789") for _ in range(rng.choice([4, 6, 6, 6, 8])))
            voice = voices.names[i % len(voices.names)]
            speed = rng.choice([0.9, 1.0, 1.15])
            style = ["commas", "fast", "grouped"][i // len(voices.names) % 3]
            channel = list(CHANNELS)[rng.randrange(3)]
            times = 1 if rng.random() < 0.3 else 2
            text = written(words_of(lang, code, rng), style)
            gap = lambda s: np.zeros(int(RATE * s), dtype=np.float32)
            digits = voices.fresh(voice, text, speed)
            digits = trim(digits)
            parts = [gap(0.4), voices.speak(voice, rng.choice(spec["intro"]), speed), gap(0.35)]
            begins = sum(map(len, parts)) / RATE
            parts.append(digits)
            ends = sum(map(len, parts)) / RATE
            if times == 2:
                parts += [gap(0.7), voices.speak(voice, rng.choice(spec["again"]), speed), gap(0.35), digits]
            parts += [gap(0.6), voices.speak(voice, spec["outro"], speed), gap(0.8)]
            pcm = telephone(np.concatenate(parts), CHANNELS[channel], rng.choice(["alaw", "mulaw"]), noise)
            name = f"{lang}/{i:03d}.s16"
            (a.out / name).write_bytes(pcm)
            rows.append({"file": name, "lang": lang, "code": code, "times": times, "voice": voice, "style": style,
                         "channel": channel, "begins": begins, "ends": ends, "seconds": len(pcm) / 16000})
        (folder / "clips.jsonl").write_text("".join(json.dumps(r, ensure_ascii=False) + "\n" for r in rows))
        print(lang, len(rows), "clips", round(sum(r["seconds"] for r in rows)), "seconds")


main()
