# Changelog

## 0.1.0 (2026-11-29)


### Features

* **go:** add fldlint-sarif, an optional SARIF converter for fldlint -json ([#73](https://github.com/jh125486/fldlint/issues/73)) ([2219363](https://github.com/jh125486/fldlint/commit/2219363062328c9a5ed34dc6a3652dd22ab3b3b5))
* **go:** analyzer core ([#29](https://github.com/jh125486/fldlint/issues/29)) ([91016a5](https://github.com/jh125486/fldlint/commit/91016a5ef0a561638651ff8455f87b5ed2093a2c)), closes [#17](https://github.com/jh125486/fldlint/issues/17)
* **go:** baseline and occurrence numbering, task parity ([#19](https://github.com/jh125486/fldlint/issues/19)) ([#58](https://github.com/jh125486/fldlint/issues/58)) ([8d928e8](https://github.com/jh125486/fldlint/commit/8d928e84d28c94e928634ad65ae2c82316f79fb6))
* scaffold fldlint monorepo (spec, JS and Go harnesses, CI) ([#1](https://github.com/jh125486/fldlint/issues/1)) ([5e52dc1](https://github.com/jh125486/fldlint/commit/5e52dc1a677833730b2935176618385970435017))
* **spec:** add receiver-unproven skip, ADR 010 and fixtures (M0.5) ([#26](https://github.com/jh125486/fldlint/issues/26)) ([86df6b9](https://github.com/jh125486/fldlint/commit/86df6b92dd02b8b23a2fa64625eb5e47220dc75b))
* **spec:** argCount arity for report-only rules ([#37](https://github.com/jh125486/fldlint/issues/37)) ([#57](https://github.com/jh125486/fldlint/issues/57)) ([42b5b16](https://github.com/jh125486/fldlint/commit/42b5b16a5bf1b122ede5e52cee22e4c76aa2a65e))


### Bug Fixes

* **fingerprint:** key report-only rules; ill-formed keys are not static ([#41](https://github.com/jh125486/fldlint/issues/41)) ([4c1e8fb](https://github.com/jh125486/fldlint/commit/4c1e8fb12c2726b983d36f2ccec2b7820fdcc05d)), closes [#40](https://github.com/jh125486/fldlint/issues/40)
* keep comments inside rewritten calls, or report the call without a fix (JS and Go) ([#56](https://github.com/jh125486/fldlint/issues/56)) ([fb18145](https://github.com/jh125486/fldlint/commit/fb181457f765fbb938024e9f9726e0dadcaccf16))
* read the flag key in method expressions and parenthesized keys; no-fix on comments inside key parentheses ([#84](https://github.com/jh125486/fldlint/issues/84)) ([d01c1ea](https://github.com/jh125486/fldlint/commit/d01c1ea389e58f38f4439c78ed81adca4f02ad6b))
* **spec:** align YAML scalar typing between the JS and Go loaders ([#39](https://github.com/jh125486/fldlint/issues/39)) ([f9b2660](https://github.com/jh125486/fldlint/commit/f9b266052012a6119a977acb888d64c93e4e524d))
