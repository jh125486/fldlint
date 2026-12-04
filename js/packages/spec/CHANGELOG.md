# Changelog

## 0.1.0 (2026-12-04)


### Features

* **java:** bool-variation OpenRewrite recipe with binding proof and call-site skips ([#10](https://github.com/jh125486/fldlint/issues/10)) ([#60](https://github.com/jh125486/fldlint/issues/60)) ([b6b4977](https://github.com/jh125486/fldlint/commit/b6b49771e7079dc0c8e58430007b4dc9bfa0e4a4))
* **java:** remaining Java rules, report-only skips and Java fixture coverage ([#11](https://github.com/jh125486/fldlint/issues/11)) ([#62](https://github.com/jh125486/fldlint/issues/62)) ([b1df2cc](https://github.com/jh125486/fldlint/commit/b1df2cc85f5f04c5dde01769d0c50e26ca8a0cb3))
* **js:** engine core, fingerprint and baseline ([#13](https://github.com/jh125486/fldlint/issues/13), [#19](https://github.com/jh125486/fldlint/issues/19) JS side) ([#27](https://github.com/jh125486/fldlint/issues/27)) ([f57d404](https://github.com/jh125486/fldlint/commit/f57d404b81b41fb372ba943501061e6f862965c5))
* scaffold fldlint monorepo (spec, JS and Go harnesses, CI) ([#1](https://github.com/jh125486/fldlint/issues/1)) ([5e52dc1](https://github.com/jh125486/fldlint/commit/5e52dc1a677833730b2935176618385970435017))
* **spec:** add receiver-unproven skip, ADR 010 and fixtures (M0.5) ([#26](https://github.com/jh125486/fldlint/issues/26)) ([86df6b9](https://github.com/jh125486/fldlint/commit/86df6b92dd02b8b23a2fa64625eb5e47220dc75b))
* **spec:** argCount arity for report-only rules ([#37](https://github.com/jh125486/fldlint/issues/37)) ([#57](https://github.com/jh125486/fldlint/issues/57)) ([42b5b16](https://github.com/jh125486/fldlint/commit/42b5b16a5bf1b122ede5e52cee22e4c76aa2a65e))


### Bug Fixes

* **fingerprint:** key report-only rules; ill-formed keys are not static ([#41](https://github.com/jh125486/fldlint/issues/41)) ([4c1e8fb](https://github.com/jh125486/fldlint/commit/4c1e8fb12c2726b983d36f2ccec2b7820fdcc05d)), closes [#40](https://github.com/jh125486/fldlint/issues/40)
* keep comments inside rewritten calls, or report the call without a fix (JS and Go) ([#56](https://github.com/jh125486/fldlint/issues/56)) ([fb18145](https://github.com/jh125486/fldlint/commit/fb181457f765fbb938024e9f9726e0dadcaccf16))
* **spec:** align YAML scalar typing between the JS and Go loaders ([#39](https://github.com/jh125486/fldlint/issues/39)) ([f9b2660](https://github.com/jh125486/fldlint/commit/f9b266052012a6119a977acb888d64c93e4e524d))
