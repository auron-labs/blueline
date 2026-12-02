# Changelog

## [0.2.0](https://github.com/auron-labs/blueline/compare/v0.1.0...v0.2.0) (2026-12-02)


### Features

* adopt mygo-framework v2 for logging, error reporting, prefs and HTTP ([1360bb1](https://github.com/auron-labs/blueline/commit/1360bb1b0b74f80715f96e3da9f60ba0baddb93c))
* adopt mygo-framework v2 for logging, error reporting, prefs and HTTP ([95d5627](https://github.com/auron-labs/blueline/commit/95d56271d1c11bdf260265573abe1157fd219e4f))
* **agent:** grow the prompt field with its text ([9d33a38](https://github.com/auron-labs/blueline/commit/9d33a38a5f7f15b9e859c4e12b734f03dd383b80))
* **agent:** preload Iconify icons in agent flows ([d6dfa62](https://github.com/auron-labs/blueline/commit/d6dfa6251082cae775f61456349fea1ac9a4a5cb))
* **agent:** show sub-agents and their calls in the sidebar ([8581c43](https://github.com/auron-labs/blueline/commit/8581c43326821c63c2453a3b2c20176628d9e3cb))
* **cli:** add --all to export every project design for agents ([5f1350f](https://github.com/auron-labs/blueline/commit/5f1350f01a589a3f1361165d504a69933b76ca7e))
* **cli:** add --all to export every project design for agents ([9a98785](https://github.com/auron-labs/blueline/commit/9a987857a498b3a2317fb6b56c6e29d67dc867cd))
* **editor:** group similar-height designs when mosaicking ([faeb6f6](https://github.com/auron-labs/blueline/commit/faeb6f6cb2fad6e7296cd22dddcebae947cebda1))
* **fonts:** bundle Inter italic faces ([3f451e6](https://github.com/auron-labs/blueline/commit/3f451e6cce19b6c8ef9e583b0b5960085fdd87b3))
* **icons:** draw every icon from Iconify ([17e163d](https://github.com/auron-labs/blueline/commit/17e163dcd9c98772d0c575185d7175632f39a1ae))
* **icons:** parse and cache Iconify artwork ([7e4b41c](https://github.com/auron-labs/blueline/commit/7e4b41cdcc4360f6482315cc9767e68015706620))
* **implementation:** add a project report, blueline status and an Implementation tab ([e58c865](https://github.com/auron-labs/blueline/commit/e58c865024db0ac6e590ebeae409a2d924d52d96))
* **implementation:** link design-system tokens to theme files ([4772387](https://github.com/auron-labs/blueline/commit/47723870be140f317dea175e8dc538433c197bf2))
* **implementation:** list interface code that has no design ([c192cff](https://github.com/auron-labs/blueline/commit/c192cff9861ff791aae4cac4f9553f8340801032))
* **implementation:** reconcile stale links with the agent ([10a14bc](https://github.com/auron-labs/blueline/commit/10a14bc2d42416bb7b3d267bf5bcbfe728abeecf))
* **implementation:** show what changed since a link was stamped ([4fd72aa](https://github.com/auron-labs/blueline/commit/4fd72aa3dba46ea5cffc18b4a9c32f0e08584534))
* **implementation:** show what drifted between designs and code, project-wide ([f91d783](https://github.com/auron-labs/blueline/commit/f91d783df277455bd80df02a0da67e5818166586))
* **render:** draw and export Iconify artwork ([703b301](https://github.com/auron-labs/blueline/commit/703b3014177badb3e85509cecfbb75f2177305e4))
* search projects on Home and offer to re-initialize a missing .blueline folder ([0df592b](https://github.com/auron-labs/blueline/commit/0df592bc6420847b532e89647e0ce168d7eca127))
* send a page from the browser to Blueline ([0bed149](https://github.com/auron-labs/blueline/commit/0bed149bfcf1914bf5df3a4f0035a27e8725bd5c))
* send a page from the browser to Blueline ([a8ea1a6](https://github.com/auron-labs/blueline/commit/a8ea1a63cabb3e963cd6f155920a974205d03dc2))
* send a page from the browser to Blueline ([a59f203](https://github.com/auron-labs/blueline/commit/a59f2036f8a0158e8fe95121f3e30c86967b3ac0))
* **session:** load Iconify icons on demand ([86ed1af](https://github.com/auron-labs/blueline/commit/86ed1afd8adaf511a26a72bfa30c3013abf7d7ab))


### Bug Fixes

* **agent:** keep the prompt focused after pasting an image ([3e32faf](https://github.com/auron-labs/blueline/commit/3e32fafa361f684b77dac101e9e44531c9605463))
* **agent:** report empty thinking so the chat shows activity ([f1ffbfc](https://github.com/auron-labs/blueline/commit/f1ffbfcc93614d8e583c25b2a9a4695a3a3d37e1))
* **agent:** show live thinking and working status in the sidebar ([a9824c6](https://github.com/auron-labs/blueline/commit/a9824c680355f287326685c8f42943e320e0f0e5))
* **extension:** polish popup design ([#15](https://github.com/auron-labs/blueline/issues/15)) ([42cbed3](https://github.com/auron-labs/blueline/commit/42cbed3c7361e41046f49b8042a48bc2f4b37463))
* hide the collapsed new-design form ([c89f301](https://github.com/auron-labs/blueline/commit/c89f30141173116a549c5fc01c34752428cd2b8c))
* **iconify:** load editor edits and harden artwork ([ef3ede1](https://github.com/auron-labs/blueline/commit/ef3ede1857ddedb780fc64fc738181a969ae94e7))
* **icons:** allowlist Iconify artwork elements and write plain href ([dc5f77c](https://github.com/auron-labs/blueline/commit/dc5f77c85fcb4fdea702cca1697531f61313cbcc))
* **icons:** drop comments and processing instructions from Iconify artwork ([84e715b](https://github.com/auron-labs/blueline/commit/84e715b73625e858d9a0641d89b9fc2870a4518a))
* **markup:** export Iconify artwork as valid JSX ([00e7ab9](https://github.com/auron-labs/blueline/commit/00e7ab9773b7845c51c6764c0bd07f4cd050b7fb))
* missing variables on a design system trigger design_check failure ([4768350](https://github.com/auron-labs/blueline/commit/4768350f27e3ca3119b95a17ba3a84e54fc80d06))
* missing variables on a design system trigger design_check failure ([7cae11c](https://github.com/auron-labs/blueline/commit/7cae11c6c42f3ae0a3111e30885f6b82c223af0b))
* **session:** serialize offscreen rendering ([2c35610](https://github.com/auron-labs/blueline/commit/2c35610a1c3ffc73f2d06b4830dac6c637627d08))
* **undostore:** stop a rename racing the open-time collect from deleting step files ([4c9743d](https://github.com/auron-labs/blueline/commit/4c9743d1f90efbd48282910c48f0a2c6ff17c1cb))


### Performance Improvements

* **editor:** stop canvas frames re-checking the whole design ([b8e2aa9](https://github.com/auron-labs/blueline/commit/b8e2aa960297f47f507a77d4779b73cb37ceb1a8))
* **editor:** stop canvas frames re-checking the whole design ([6c48895](https://github.com/auron-labs/blueline/commit/6c488956fdad70973bed9473188d8aa1fe025c31))
