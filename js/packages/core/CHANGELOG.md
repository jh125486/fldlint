# Changelog

## 0.1.0 (2026-12-04)


### Features

* **js:** engine core, fingerprint and baseline ([#13](https://github.com/jh125486/fldlint/issues/13), [#19](https://github.com/jh125486/fldlint/issues/19) JS side) ([#27](https://github.com/jh125486/fldlint/issues/27)) ([f57d404](https://github.com/jh125486/fldlint/commit/f57d404b81b41fb372ba943501061e6f862965c5))
* **js:** follow relative imports to prove a client defined in another file ([#126](https://github.com/jh125486/fldlint/issues/126)) ([e5c65f4](https://github.com/jh125486/fldlint/commit/e5c65f4aa5c51f056dc1eddf4ead4ce7c0ec9bf8))
* **spec:** argCount arity for report-only rules ([#37](https://github.com/jh125486/fldlint/issues/37)) ([#57](https://github.com/jh125486/fldlint/issues/57)) ([42b5b16](https://github.com/jh125486/fldlint/commit/42b5b16a5bf1b122ede5e52cee22e4c76aa2a65e))


### Bug Fixes

* **fingerprint:** key report-only rules; ill-formed keys are not static ([#41](https://github.com/jh125486/fldlint/issues/41)) ([4c1e8fb](https://github.com/jh125486/fldlint/commit/4c1e8fb12c2726b983d36f2ccec2b7820fdcc05d)), closes [#40](https://github.com/jh125486/fldlint/issues/40)
* **js,java:** skip and report files that are not valid UTF-8 ([#116](https://github.com/jh125486/fldlint/issues/116)) ([e23a56f](https://github.com/jh125486/fldlint/commit/e23a56f9c5fb7d8bc1286a4dc943b3bdb516958e))
* **js:** optional visitorKeys in detect, distrust reassigned global require ([#48](https://github.com/jh125486/fldlint/issues/48)) ([ed58b56](https://github.com/jh125486/fldlint/commit/ed58b564a89fc141ef247a881af2a87ca85d1cf9))
* keep comments inside rewritten calls, or report the call without a fix (JS and Go) ([#56](https://github.com/jh125486/fldlint/issues/56)) ([fb18145](https://github.com/jh125486/fldlint/commit/fb181457f765fbb938024e9f9726e0dadcaccf16))
* read the flag key in method expressions and parenthesized keys; no-fix on comments inside key parentheses ([#84](https://github.com/jh125486/fldlint/issues/84)) ([d01c1ea](https://github.com/jh125486/fldlint/commit/d01c1ea389e58f38f4439c78ed81adca4f02ad6b))


### Dependencies

* The following workspace dependencies were updated
  * dependencies
    * @fldlint/spec bumped from 0.0.0 to 0.1.0
