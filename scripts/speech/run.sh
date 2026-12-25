#!/usr/bin/env bash
set -euo pipefail

models="${1:?folder with vosk/, sherpa/ and sounds/}"
limit="${2:-0}"
only="${3:-.}"
here="$(cd "$(dirname "$0")" && pwd)"

digits() {
	case "$1" in
	en) echo "zero oh one two three four five six seven eight nine double" ;;
	de) echo "null eins zwei zwo drei vier fünf sechs sieben acht neun" ;;
	es) echo "cero uno dos tres cuatro cinco seis siete ocho nueve" ;;
	fr) echo "zéro un deux trois quatre cinq six sept huit neuf" ;;
	pl) echo "zero jeden dwa trzy cztery pięć sześć siedem osiem dziewięć" ;;
	ru) echo "ноль один два три четыре пять шесть семь восемь девять" ;;
	uk) echo "нуль один два три чотири п'ять шість сім вісім дев'ять" ;;
	esac
}

sentences() {
	case "$1" in
	en) echo "your verification code is hello here the you asked for a again i repeat thank goodbye" ;;
	de) echo "ihr bestätigungscode lautet guten tag hier ist code ich wiederhole noch einmal vielen dank auf wiederhören" ;;
	es) echo "su código de verificación es hola este repito nuevo gracias adiós" ;;
	fr) echo "votre code de vérification est bonjour voici je répète encore une fois merci au revoir" ;;
	pl) echo "twój kod weryfikacyjny to dzień dobry oto powtarzam jeszcze raz dziękuję do widzenia" ;;
	ru) echo "ваш код подтверждения здравствуйте вот повторяю ещё раз спасибо до свидания" ;;
	uk) echo "ваш код підтвердження добрий день ось повторюю ще раз дякую до побачення" ;;
	esac
}

try() {
	local engine="$1" name="$2" lang="$3" model="$4"
	[[ "$name.$lang" =~ $only ]] || return 0
	[[ "$engine" == whispercpp ]] && python="$models/venv/w/bin/python" || python="$models/venv/e/bin/python"
	"$python" -I "$here/recognise.py" --engine "$engine" --name "$name" --lang "$lang" --model "$model" \
		--sounds "$models/sounds" --out "$models/results" --limit "$limit" "${@:5}"
}

for lang in en de es fr pl ru uk; do
	vosk="$(echo "$models"/vosk/vosk-model-small-"$lang"-*)"
	try vosk vosk "$lang" "$vosk"
	try vosk vosk-digits "$lang" "$vosk" --grammar "$(digits "$lang")"
	try vosk vosk-told "$lang" "$vosk" --grammar "$(digits "$lang") $(sentences "$lang")"
	try offline fastconformer "$lang" "$(echo "$models"/sherpa/*-be-de-en-es-fr-hr-it-pl-ru-uk-20k-int8)"
	try offline whisper-tiny "$lang" "$models/sherpa/sherpa-onnx-whisper-tiny"
	try offline whisper-base "$lang" "$models/sherpa/sherpa-onnx-whisper-base"
	try whispercpp whisper-base-q5 "$lang" "$models/ggml/ggml-base-q5_1.bin"
	try whispercpp whisper-base-q5-told "$lang" "$models/ggml/ggml-base-q5_1.bin" --grammar "4 8 2 0 7 1 1 3 9 5 6."
	try whispercpp whisper-small-q5-told "$lang" "$models/ggml/ggml-small-q5_1.bin" --grammar "4 8 2 0 7 1 1 3 9 5 6."
	case "$lang" in
	en | de | es | fr) try online kroko "$lang" "$(echo "$models"/sherpa/*-"$lang"-kroko-*)" ;;
	ru)
		try online t-one ru "$(echo "$models"/sherpa/*-t-one-*)"
		try online zipformer-small ru "$(echo "$models"/sherpa/*-small-ru-vosk-int8-*)"
		;;
	esac
done
