# Changelog

## 0.1.0 (2026-12-04)


### Features

* **eslint-plugin:** eslint-plugin-fldlint ([#33](https://github.com/jh125486/fldlint/issues/33)) ([06c2a5c](https://github.com/jh125486/fldlint/commit/06c2a5cef96e714a417eb4ee3f6ce6cc60895494)), closes [#14](https://github.com/jh125486/fldlint/issues/14)
* **js:** follow relative imports to prove a client defined in another file ([#126](https://github.com/jh125486/fldlint/issues/126)) ([e5c65f4](https://github.com/jh125486/fldlint/commit/e5c65f4aa5c51f056dc1eddf4ead4ce7c0ec9bf8))
* scaffold fldlint monorepo (spec, JS and Go harnesses, CI) ([#1](https://github.com/jh125486/fldlint/issues/1)) ([5e52dc1](https://github.com/jh125486/fldlint/commit/5e52dc1a677833730b2935176618385970435017))


### Bug Fixes

* **js,java:** skip and report files that are not valid UTF-8 ([#116](https://github.com/jh125486/fldlint/issues/116)) ([e23a56f](https://github.com/jh125486/fldlint/commit/e23a56f9c5fb7d8bc1286a4dc943b3bdb516958e))
* keep comments inside rewritten calls, or report the call without a fix (JS and Go) ([#56](https://github.com/jh125486/fldlint/issues/56)) ([fb18145](https://github.com/jh125486/fldlint/commit/fb181457f765fbb938024e9f9726e0dadcaccf16))
* read the flag key in method expressions and parenthesized keys; no-fix on comments inside key parentheses ([#84](https://github.com/jh125486/fldlint/issues/84)) ([d01c1ea](https://github.com/jh125486/fldlint/commit/d01c1ea389e58f38f4439c78ed81adca4f02ad6b))


### Dependencies

* The following workspace dependencies were updated
  * dependencies
    * @fldlint/core bumped from 0.0.0 to 0.1.0
    * @fldlint/spec bumped from 0.0.0 to 0.1.0
