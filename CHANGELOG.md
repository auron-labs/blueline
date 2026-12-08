# Changelog

## [0.4.0](https://github.com/auron-labs/blueline/compare/v0.3.0...v0.4.0) (2026-12-08)


### Features

* **editor:** add grouped agent feed with usage tracking ([69bfad1](https://github.com/auron-labs/blueline/commit/69bfad1991896fef9b518784a8ba0618627af59b))
* **editor:** add grouped agent feed with usage tracking ([7154329](https://github.com/auron-labs/blueline/commit/7154329bfeb03d1d05d13bd01088affd7a9974cb))
* **editor:** replace settings window with a dedicated page ([0775103](https://github.com/auron-labs/blueline/commit/0775103387f78ced1cc85e30557fae8183c2fcbc))
* **editor:** replace settings window with a dedicated page ([bc45b0a](https://github.com/auron-labs/blueline/commit/bc45b0a335d9e1bb2e25405e3f80bb2576915e99))
* **website:** add marketing site from the website design ([43c42f0](https://github.com/auron-labs/blueline/commit/43c42f021cd766bee519933f73a497232399c93d))
* **website:** lighten design system section and add agent panel shot ([48a35fb](https://github.com/auron-labs/blueline/commit/48a35fb435a89e5f17c9a406f67df2c36099867a))


### Bug Fixes

* **agent:** report provider errors with context and log process exits ([b0263ca](https://github.com/auron-labs/blueline/commit/b0263ca9dabb6d2a8e43d97b36b89c69580f72f5))
* **agent:** report provider errors with context and log process exits ([0cf5ad4](https://github.com/auron-labs/blueline/commit/0cf5ad4b7abc4e8a8b5522a0d4e62076daee3c31))
* **fonts:** load all faces, library fonts and instance text ([b37ff15](https://github.com/auron-labs/blueline/commit/b37ff152041b27e802d8287fcbfe950a9ba588ff))
* **fonts:** load all faces, library fonts and instance text ([624978e](https://github.com/auron-labs/blueline/commit/624978efb1ad2d7a31db4bbecec697446447633a))
* hide console windows when starting child processes ([3949453](https://github.com/auron-labs/blueline/commit/3949453c9d20a8bc72b8f64496c96e17c6bf8c98))
* hide console windows when starting child processes ([9815895](https://github.com/auron-labs/blueline/commit/9815895830bf6e804367f888555197474bc0fad3))
* website deployment ([b03c289](https://github.com/auron-labs/blueline/commit/b03c2899422b7caa2b6d37d9b565dbcd5622e6a7))

## [0.3.0](https://github.com/auron-labs/blueline/compare/v0.2.0...v0.3.0) (2026-12-06)


### Features

* add video demo ([25afe71](https://github.com/auron-labs/blueline/commit/25afe71409a419a488421dad24bdb95903714ae7))
* **agent:** add copy buttons and timestamps to messages ([b1b668e](https://github.com/auron-labs/blueline/commit/b1b668eb7f315ce6371cf78367457c70a8886f9d))
* **ble:** detect repeated subtrees ([408068d](https://github.com/auron-labs/blueline/commit/408068d85367ce6e303e11e2164e7b2c57d5f563))
* **editor:** allow rebinding keyboard shortcuts in settings ([20dd615](https://github.com/auron-labs/blueline/commit/20dd61545786e3afdf3a0a60839351a8f5e418c1))
* **editor:** choose the canvas theme in Properties, per design or frame ([60ef5f4](https://github.com/auron-labs/blueline/commit/60ef5f418d5512b7b2ea59dc1d97e691239bc082))
* **editor:** group screens on the canvas into sections ([4f82003](https://github.com/auron-labs/blueline/commit/4f820034e5d57e2b10ecd1e5a601ea2f2d09b6d0))
* **editor:** open the notified project when a notification is clicked ([00cc25a](https://github.com/auron-labs/blueline/commit/00cc25a0f1809092f763f3cf90721220ca00aa6f))
* **editor:** paste HTML snippets onto the canvas as layers ([bdcfd33](https://github.com/auron-labs/blueline/commit/bdcfd33c570c8135430e4406f776c103643fd8ba))
* **editor:** rebuild the Assets sidebar to match its design ([226fe26](https://github.com/auron-labs/blueline/commit/226fe26bb95ac9f3672d195aa90317b23f013b16))
* **editor:** shrink images pasted into the agent prompt ([fa6bfb8](https://github.com/auron-labs/blueline/commit/fa6bfb8c854cd18b7a4b75c9d871fd91fda7950e))
* **implementation:** enable tracking by default ([3e06001](https://github.com/auron-labs/blueline/commit/3e0600179e06b1455eab10ce8aefc1ad03cbc3fa))
* offer to repair ble file on corruption ([39a0985](https://github.com/auron-labs/blueline/commit/39a09853dd832b763c6c21c6ca73eed7ff48b0d4))
* **settings:** add troubleshooting section with debug agent logging ([233d8e0](https://github.com/auron-labs/blueline/commit/233d8e004e9aba1c9c71d3203bd47edc8ad33e36))
* **toolhost:** scan projects for component candidates ([e412014](https://github.com/auron-labs/blueline/commit/e4120144b7bc712bda67917c01efc35333ebc364))


### Bug Fixes

* **editor:** hide console window when probing cli version ([30440e4](https://github.com/auron-labs/blueline/commit/30440e404eb0624429759f1ded69b2308137936c))
* **editor:** hold the paste size cap and shrink off the UI thread ([ddd6af0](https://github.com/auron-labs/blueline/commit/ddd6af0a717852e6fa5b07f86c78322c911ac453))
* **editor:** keep selected container on right-click over its content ([7aa5a40](https://github.com/auron-labs/blueline/commit/7aa5a40d35767d663149bc834448558ec0bbfb5e))
* **editor:** name a hovered screen only once ([9531b01](https://github.com/auron-labs/blueline/commit/9531b0168d612b78b038a7f8106f0a1f47854537))
* **editor:** return nil when the app exits cleanly ([05cffa8](https://github.com/auron-labs/blueline/commit/05cffa85071575f088ba60b2e1d995b53dddcb54))
* **extension:** make picking elements reliable ([1eeaa1b](https://github.com/auron-labs/blueline/commit/1eeaa1b340ed1f039c9cb67f3942ef704dd1c59c))
* **extension:** make picking elements reliable ([013fcb8](https://github.com/auron-labs/blueline/commit/013fcb89e9e027ed4d2b1539a3b00c5dd1497487))
* **extension:** match the popup to its design ([277a79c](https://github.com/auron-labs/blueline/commit/277a79c2eb7705f109ea568e6d6f6131666ca6e9))
* **extension:** pick elements inside frames ([f957054](https://github.com/auron-labs/blueline/commit/f95705462a2ac4ee08dc8efa0f1a9a3d7cd43a86))
* **extension:** pick elements inside frames ([3f8ef74](https://github.com/auron-labs/blueline/commit/3f8ef74b132cc9054214d846c2ae662260b7567b))
* **extension:** pick elements with touch input ([10b675e](https://github.com/auron-labs/blueline/commit/10b675e8109d149a4f8e7847b7fb7de156712be4))
* **extension:** pick elements with touch input ([b181039](https://github.com/auron-labs/blueline/commit/b1810396d30ebbb9fc3814b0d32f5427b29de50a))
* **toolhost:** bound component candidate payloads ([cda2013](https://github.com/auron-labs/blueline/commit/cda2013a05d1e7db360ec4d6b8b44d953903b47b))
* **toolhost:** key component scans by document identity ([cb59534](https://github.com/auron-labs/blueline/commit/cb59534d7d35f867570d9f8f748de84026068e98))


### Performance Improvements

* **ble:** tighten component variants ([7a2cf49](https://github.com/auron-labs/blueline/commit/7a2cf49ab2274c6abbacdcf60ffd90e4b83de774))
* **editor:** index screen titles once per layout ([9fdc018](https://github.com/auron-labs/blueline/commit/9fdc01831142f60e0595d5acf7d352cd792de875))
* speed up image/PDF export and canvas zoom on large designs ([35dfdc6](https://github.com/auron-labs/blueline/commit/35dfdc697bdd30354d740079cc162f2c0590f897))
* speed up image/PDF export and canvas zoom on large designs ([bdf09a6](https://github.com/auron-labs/blueline/commit/bdf09a60b0ae9b5ddbf8f12cd173d3ec03c1274c))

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
