# Speech models and spoken codes

Can a small model on the owner's own server read a code out of a telephone call? Measured on 2026-12-25 with `scripts/speech` (DECISIONS 297).

**Result: none is good enough yet.** The bar is 95% of codes right, no wrong code called sure, and less than 350 MiB of memory. No model reached 95% in any language over all recordings. Until one does, codes read out in calls go to the owner, who listens or plays the recording. The parser, `internal/spokencode`, needs no model and stays: it can also read what a model by key wrote down.

What to try next, in this order:

1. **Real calls first.** Everything here is a computer's voice over a made-up line. Twenty recordings of real calls per language say more than any further model.
2. **sherpa-onnx as the engine**, not Vosk. Of what fits into 350 MiB it did best in German and French (Kroko) and in Russian (the small Zipformer), and it was sure of one wrong code in 300. The licence of Kroko must be cleared before anything ships. The Spanish Kroko needs 433 MiB, over the limit.
3. **English alone could start with whisper.cpp** (Whisper base, q5_1, with a prompt of digits): 44 of 45 codes right on clean and noisy lines, with 221 MiB. Its mistakes are the dangerous kind, see below, so it may only suggest.

Polish and Ukrainian have no candidate. Vosk reads Polish well on a clean line only.

## Codes right

Percent of the codes, and in brackets on a clean, a noisy and a bad line. There are 60 codes per language, so a figure can be off by about 12 points either way, and those in brackets, of 14 to 29 codes, by more than 20.

| Engine and model                                 | en                        | de                        | es                      | fr                        | pl                        | ru                      | uk                    |
| ------------------------------------------------ | ------------------------- | ------------------------- | ----------------------- | ------------------------- | ------------------------- | ----------------------- | --------------------- |
| Vosk small, free                                 | 20.0 (41.7 / 9.5 / 0)     | 6.7 (18.2 / 0 / 0)        | 63.3 (95.7 / 76.5 / 15) | 13.3 (57.1 / 0 / 0)       | 41.7 (78.9 / 40.9 / 5.3)  | 23.3 (64.7 / 15 / 0)    | 8.3 (22.2 / 4.3 / 0)  |
| Vosk small, digits only                          | 45.0 (58.3 / 57.1 / 6.7)  | 6.7 (9.1 / 9.5 / 0)       | 23.3 (13 / 58.8 / 5)    | 15.0 (64.3 / 0 / 0)       | 16.7 (21.1 / 13.6 / 15.8) | 30.0 (70.6 / 30 / 0)    | 0.0 (0 / 0 / 0)       |
| Vosk small, digits and the sentences of the test | 33.3 (54.2 / 33.3 / 0)    | 41.7 (90.9 / 23.8 / 0)    | 61.7 (100 / 70.6 / 10)  | 16.7 (71.4 / 0 / 0)       | 58.3 (100 / 59.1 / 15.8)  | 31.7 (70.6 / 35 / 0)    | 0.0 (0 / 0 / 0)       |
| sherpa-onnx, Kroko 2025-08                       | 78.3 (79.2 / 90.5 / 60)   | 63.3 (86.4 / 66.7 / 29.4) | 71.7 (100 / 76.5 / 35)  | 53.3 (64.3 / 76.5 / 34.5) | -                         | -                       | -                     |
| sherpa-onnx, T-one 2025-09                       | -                         | -                         | -                       | -                         | -                         | 80.0 (76.5 / 90 / 73.9) | -                     |
| sherpa-onnx, small Zipformer 2025-08             | -                         | -                         | -                       | -                         | -                         | 70.0 (64.7 / 85 / 60.9) | -                     |
| sherpa-onnx, FastConformer CTC, ten languages    | 60.0 (91.7 / 52.4 / 20)   | 10.0 (27.3 / 0 / 0)       | 15.0 (17.4 / 29.4 / 0)  | 15.0 (28.6 / 29.4 / 0)    | 16.7 (31.6 / 18.2 / 0)    | 40.0 (41.2 / 60 / 21.7) | 8.3 (27.8 / 0 / 0)    |
| sherpa-onnx, Whisper tiny                        | 60.0 (66.7 / 76.2 / 26.7) | 10.0 (22.7 / 4.8 / 0)     | -                       | -                         | -                         | -                       | -                     |
| sherpa-onnx, Whisper base                        | 66.7 (83.3 / 66.7 / 40)   | -                         | -                       | -                         | -                         | -                       | -                     |
| whisper.cpp, base q5_1                           | 76.7 (87.5 / 76.2 / 60)   | 28.3 (59.1 / 14.3 / 5.9)  | 51.7 (82.6 / 52.9 / 15) | 26.7 (57.1 / 41.2 / 3.4)  | 15.0 (31.6 / 13.6 / 0)    | 33.3 (70.6 / 40 / 0)    | 8.3 (27.8 / 0 / 0)    |
| whisper.cpp, base q5_1 with a prompt             | 88.3 (100 / 95.2 / 60)    | 38.3 (68.2 / 38.1 / 0)    | 53.3 (91.3 / 64.7 / 0)  | 35.0 (78.6 / 52.9 / 3.4)  | 36.7 (63.2 / 45.5 / 0)    | 28.3 (64.7 / 30 / 0)    | 10.0 (27.8 / 4.3 / 0) |
| whisper.cpp, small q5_1 with a prompt (30 codes) | 86.7 (80 / 100 / 71.4)    | 70.0 (83.3 / 100 / 30)    | -                       | -                         | -                         | 63.3 (62.5 / 83.3 / 40) | -                     |

- **Vosk with a grammar** takes sounds for the words it was given. With digits only, "code" and "for" become "four". In the third row it also knows nearly all words of the test sentences, which no real call would allow, so that is close to its best case. The Ukrainian model answers nothing at all with a grammar.
- **Noise and lost packets decide.** Vosk and FastConformer fall apart in most languages at 15 dB; Kroko, T-one and Whisper small hold up much better.
- **The voices matter as much as the models.** On clean and noisy lines T-one read 17 of 17 codes of the macOS voice and 14 of 20 of the Piper voice. Some of its misses may be the voice's.
- **Whisper invents.** With noise it may repeat one digit up to its limit, and with fast digits it drops or swaps some while the text looks perfect.

## Digits right

Percent of all digits read out, over all lines: 100 less the digits left out, swapped or invented, and never below 0.

| Engine and model                                 | en   | de   | es   | fr   | pl   | ru   | uk   |
| ------------------------------------------------ | ---- | ---- | ---- | ---- | ---- | ---- | ---- |
| Vosk small, free                                 | 61.7 | 30.1 | 78.0 | 35.4 | 70.4 | 44.8 | 35.8 |
| Vosk small, digits only                          | 74.1 | 48.8 | 71.2 | 42.9 | 55.7 | 52.0 | 0.3  |
| Vosk small, digits and the sentences of the test | 74.7 | 61.3 | 78.5 | 42.1 | 78.4 | 54.3 | 0.3  |
| sherpa-onnx, Kroko 2025-08                       | 91.9 | 86.5 | 85.3 | 79.0 | -    | -    | -    |
| sherpa-onnx, T-one 2025-09                       | -    | -    | -    | -    | -    | 89.6 | -    |
| sherpa-onnx, small Zipformer 2025-08             | -    | -    | -    | -    | -    | 86.6 | -    |
| sherpa-onnx, FastConformer CTC, ten languages    | 83.2 | 34.5 | 55.0 | 41.0 | 41.4 | 65.7 | 32.0 |
| sherpa-onnx, Whisper tiny                        | 80.5 | 27.1 | -    | -    | -    | -    | -    |
| sherpa-onnx, Whisper base                        | 86.3 | -    | -    | -    | -    | -    | -    |
| whisper.cpp, base q5_1                           | 92.0 | 48.4 | 61.0 | 64.3 | 31.2 | 58.2 | 35.5 |
| whisper.cpp, base q5_1 with a prompt             | 94.9 | 0.0  | 0.0  | 21.6 | 0.0  | 0.0  | 5.5  |
| whisper.cpp, small q5_1 with a prompt (30 codes) | 95.3 | 89.6 | -    | -    | -    | 77.4 | -    |

The zeros of Whisper with a prompt are its loops: in many calls it writes about 200 invented digits, and those outweigh all the others. The parser refuses most of those, which is why its codes are better than its digits.

## Sure codes

Percent of the codes said twice that `spokencode` calls sure and that are right, and how many it called sure although they were wrong.

| Engine and model                                 | en   | de   | es   | fr   | pl   | ru   | uk  | Sure and wrong, all languages together |
| ------------------------------------------------ | ---- | ---- | ---- | ---- | ---- | ---- | --- | -------------------------------------- |
| Vosk small, free                                 | 16.2 | 4.3  | 46.3 | 9.3  | 25.6 | 14.3 | 5.1 | 0                                      |
| Vosk small, digits only                          | 29.7 | 0.0  | 7.3  | 9.3  | 4.7  | 7.1  | 0.0 | 0                                      |
| Vosk small, digits and the sentences of the test | 8.1  | 32.6 | 43.9 | 4.7  | 44.2 | 26.2 | 0.0 | 0                                      |
| sherpa-onnx, Kroko 2025-08                       | 59.5 | 50.0 | 48.8 | 30.2 | -    | -    | -   | 1                                      |
| sherpa-onnx, T-one 2025-09                       | -    | -    | -    | -    | -    | 69.0 | -   | 0                                      |
| sherpa-onnx, small Zipformer 2025-08             | -    | -    | -    | -    | -    | 61.9 | -   | 0                                      |
| sherpa-onnx, FastConformer CTC, ten languages    | 45.9 | 4.3  | 7.3  | 2.3  | 11.6 | 23.8 | 7.7 | 1                                      |
| sherpa-onnx, Whisper tiny                        | 35.1 | 8.7  | -    | -    | -    | -    | -   | 3                                      |
| sherpa-onnx, Whisper base                        | 67.6 | -    | -    | -    | -    | -    | -   | 0                                      |
| whisper.cpp, base q5_1                           | 73.0 | 30.4 | 41.5 | 27.9 | 11.6 | 16.7 | 5.1 | 7                                      |
| whisper.cpp, base q5_1 with a prompt             | 78.4 | 32.6 | 39.0 | 32.6 | 27.9 | 16.7 | 7.7 | 8                                      |
| whisper.cpp, small q5_1 with a prompt (30 codes) | 75.0 | 72.7 | -    | -    | -    | 52.6 | -   | 3                                      |

Hearing a code twice does not protect against Whisper: a caller plays the same recording twice, and the model makes the same mistake twice, also on a clean line. Vosk was never sure of a wrong code.

## Cost

| Model                            | Licence                                                                 | Download, MiB         | Memory, MiB             | CPU seconds per second of sound | CPU seconds to load | Whole code after it was said, s |
| -------------------------------- | ----------------------------------------------------------------------- | --------------------- | ----------------------- | ------------------------------- | ------------------- | ------------------------------- |
| Vosk small, free                 | Apache-2.0                                                              | 38 to 74 per language | 203 to 287              | 0.085                           | 0.2                 | 0.1                             |
| Vosk small, with a grammar       | Apache-2.0                                                              | the same              | 122 to 215              | 0.005                           | 0.2                 | 0.1                             |
| Kroko                            | unclear: CC-BY-SA in the text of its page, "other" in its licence field | 55, Spanish 119       | 218 to 276, Spanish 433 | 0.041                           | 0.9                 | 0.9                             |
| T-one                            | Apache-2.0                                                              | 123                   | 609                     | 0.085                           | 0.7                 | 0.7                             |
| Small Zipformer, Russian         | Apache-2.0                                                              | 23                    | 136                     | 0.051                           | 0.6                 | 0.5                             |
| FastConformer CTC                | not verified                                                            | 98 for all languages  | 339 to 579              | 0.022                           | 0.4                 | after the end                   |
| Whisper tiny, base (sherpa-onnx) | MIT                                                                     | 111, 198              | 320 to 432, 640         | 0.052, 0.086                    | 0.2, 0.3            | after the end                   |
| Whisper base q5_1 (whisper.cpp)  | MIT                                                                     | 57 for all languages  | 206 to 227              | 0.076                           | 0.1                 | after the end                   |
| Whisper small q5_1 (whisper.cpp) | MIT                                                                     | 181 for all languages | 409 to 418              | 0.218                           | 0.1                 | after the end                   |

- **CPU seconds, not the clock**, in English (Russian for T-one and the Zipformer), on an Apple silicon Mac without its GPU, with 2 threads (Vosk uses one). They and the last column come from a second run of 30 codes while the Mac was quieter. The full run shared it with other work, at a load of up to 110, and used about twice as many. Small servers are likely to be slower.
- **Memory** is the peak of the process less what Python had taken before the engine was loaded.
- **The whole code after it was said** is a median over the calls in which the whole code appeared: the sound the model still needed and the time it worked. The models marked "after the end" hear nothing until the phrase is over. That takes the quiet that ends it and then the work on the whole phrase; it was not timed on its own.
- The Whisper archives of sherpa-onnx also hold larger weights that were not used.

## How it was measured

420 made-up codes of 4, 6 or 8 digits, 75 minutes of sound: English, German, Spanish and French with two macOS voices and one of Piper, Polish and Russian with one of each, Ukrainian with one macOS voice. An opening sentence, the code with commas, fast or in two groups, in about 70% of the calls a second time, a goodbye. In English also "oh" and "double", in German also "zwo". The line is described in [scripts/speech/README.md](../scripts/speech/README.md). The expected length was given to the parser.

The models: Vosk 0.3.44 with `small-en-us-0.15`, `small-de-0.15`, `small-es-0.42`, `small-fr-0.22`, `small-pl-0.22`, `small-ru-0.22` and `small-uk-v3-nano` from their maker's page; the others as sherpa-onnx packs them in its release `asr-models`, run with 2.0.4; `ggml-base-q5_1` and `ggml-small-q5_1` from the whisper.cpp project. Whisper tiny and base in sherpa-onnx ran in two and one languages only, because they need too much memory, and Whisper small with 30 codes in three.

The parser was made stricter after the first results: amounts, loops, mixed groups and counted digits stopped being sure. The table shows the strict rules, on the recordings they were found with, so on others there may be more wrong codes called sure.

## Not known

- Real callers, real lines, other codecs, people instead of computers, a caller who says "forty-eight".
- A server of 2 GiB with the phone running beside it: speed, memory and whether the picture stutters.
- More codes. 60 per language were enough to rule models out, not to accept one.
