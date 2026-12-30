# locales

Texts of popcan.app are maps by locale. `Of` gives the order in which a text is looked for: the asked locale in the spelling of `contracts/bundle`, without its region, without its script, then English (`pt-BR`, `pt`, `en`). Traditional Chinese stops at its script (`zh-Hant-HK`, `zh-Hant`, `en`), since `zh` is the other one, and `zh-HK`, `zh-MO` and `zh-TW` mean it. `Pick` takes the first text in that order that has something. What is no locale is English.
