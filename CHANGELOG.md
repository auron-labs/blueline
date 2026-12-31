# Changelog

## [0.7.0](https://github.com/auron-labs/blueline/compare/v0.6.0...v0.7.0) (2026-12-31)


### Features

* **agent:** a one-line composer, queued messages and one header row ([3dfcbe9](https://github.com/auron-labs/blueline/commit/3dfcbe9e2e3d32a249d3ed924bc47ddf8cee901f))
* **agent:** show the Agent panel as a chat ([cc156fb](https://github.com/auron-labs/blueline/commit/cc156fb3b445d62a7baf36ffa672034e3f3c8906))
* **agent:** show the conversation as chat turns ([c8b3be2](https://github.com/auron-labs/blueline/commit/c8b3be2ccca675d92c8799a85e19970497aa09b1))
* **art:** add a fibers pattern to noise for fur and felt ([027750c](https://github.com/auron-labs/blueline/commit/027750c5e0f2beefb7205db457ba17410c757c87))
* **art:** hold layers to a shape with masks ([feb33c1](https://github.com/auron-labs/blueline/commit/feb33c19c4598cd2de3291179315f6df686b9dd2))
* **art:** masks and fur texture for art files ([614bc1d](https://github.com/auron-labs/blueline/commit/614bc1d0d3c9d634af2d31c22f1ed0e60335d00f))
* **ble:** give new layers random ids ([d68e5fa](https://github.com/auron-labs/blueline/commit/d68e5fa703f240b40988534547ace25e59e505af))
* **ble:** give new layers random ids ([ab2fe9a](https://github.com/auron-labs/blueline/commit/ab2fe9a7216b43bf8fff0d9cdf0aec8d4009cad1))


### Bug Fixes

* **agent:** attach files in the order they were added ([c5a5448](https://github.com/auron-labs/blueline/commit/c5a54481cadefd7b1261cdd4a78e2d9bf317fc84))
* **agent:** keep the conversation while a newly opened tab finds its project ([ac51780](https://github.com/auron-labs/blueline/commit/ac517809f1e18f3b5531d7f6ba2c516726063ec4))
* **editor:** reopen the app window from the Dock while another window is open ([63f018e](https://github.com/auron-labs/blueline/commit/63f018ed322a9652df05670e8dec7ced320ff257))
* **editor:** reopen the app window from the Dock while another window is open ([6132ea1](https://github.com/auron-labs/blueline/commit/6132ea165a1ea4c612799700219bdea3141ef432))
* **toolhost:** check only the designs the host loaded or wrote ([872ac71](https://github.com/auron-labs/blueline/commit/872ac71d7577a42e42e03c17d74759b3517b416a))
* **toolhost:** see designs changed on disk when no file watcher can be made ([960698d](https://github.com/auron-labs/blueline/commit/960698d2e0344d7aaf2b10026e071430ddc1afe7))
* **toolhost:** see designs changed on disk when no file watcher can be made ([6900508](https://github.com/auron-labs/blueline/commit/690050811fc2ee37e246825e3a1f67e25abb1998))


### Performance Improvements

* draw vector artwork faster and write SVG without copying its images ([f6e75f1](https://github.com/auron-labs/blueline/commit/f6e75f18e104b3ab81218bc55f869099602ff3e1))
* **editor:** paint artboard previews only when the drawing changes ([0241635](https://github.com/auron-labs/blueline/commit/024163599b64e629ece712cb9a8f7b32141d8bd9))
* **export:** write SVG without copying its images ([5ddb2af](https://github.com/auron-labs/blueline/commit/5ddb2af6d298d452cc722b81b6e2a56e83815e40))
* **render:** blur layers with weights worked out beforehand ([b34bfb2](https://github.com/auron-labs/blueline/commit/b34bfb21bff1c7d064c66180113dbf40ed0fc583))
* **render:** keep parsed paths between paints ([e27e0db](https://github.com/auron-labs/blueline/commit/e27e0db36dc1a007dab5a8f7b3a440649390432e))

## [0.6.0](https://github.com/auron-labs/blueline/compare/v0.5.0...v0.6.0) (2026-12-29)


### Features

* add art files for SVG logos and illustrations ([ddcdefb](https://github.com/auron-labs/blueline/commit/ddcdefbffb04da3791fcaf34d41abd251f39a7d2))
* add responsive breakpoints for screens ([50c44c7](https://github.com/auron-labs/blueline/commit/50c44c72e477e2aa6db567b16b9d16bcf7c5a435))
* add responsive breakpoints for screens ([acbb7f3](https://github.com/auron-labs/blueline/commit/acbb7f38c4e95953ab3c9fbd5cfd06be53ac19d4))
* **agent:** keep turns running while background tasks finish ([df58d43](https://github.com/auron-labs/blueline/commit/df58d43021758b1d80b85962ff8994c7f70c7281))
* **art:** add art files for logos and illustrations ([335d835](https://github.com/auron-labs/blueline/commit/335d835f1824f420769d001b53c05d67f554503f))
* **cli:** add diff to show design changes between git revisions ([70f7f4f](https://github.com/auron-labs/blueline/commit/70f7f4fb71903e544d22da7c1937884b1d3d0bfe))
* **cli:** add diff to show design changes between git revisions ([10adf3b](https://github.com/auron-labs/blueline/commit/10adf3b09321371c729a6bf52aa3d5ecb92af1d8))
* **cli:** add merge command to combine designs ([9f66e74](https://github.com/auron-labs/blueline/commit/9f66e74819a655517bf9ed5eec509ce4065a2e0d))
* **editor:** create art files and place their artwork ([d51347c](https://github.com/auron-labs/blueline/commit/d51347c525a6f6fd96907f460ecb6ed23d36bf9e))
* **editor:** dot the designs an agent changed until they are viewed ([f4134d9](https://github.com/auron-labs/blueline/commit/f4134d987b3105e1489f740168a06af39c3f5ac2))
* **editor:** dot the designs an agent changed until they are viewed ([b95e875](https://github.com/auron-labs/blueline/commit/b95e875ee1c97625ec9ed389a9fa8b4cfdf36f84))
* **editor:** name the designs a removed artboard breaks ([88a7bd8](https://github.com/auron-labs/blueline/commit/88a7bd8d2c89640af8bb8adab5e2669edf735eaa))
* **editor:** open the command palette on a double press of Shift ([f24218b](https://github.com/auron-labs/blueline/commit/f24218b9736ceb91a2ced02c1fa6a389beb85384))
* **editor:** open the command palette on a double press of Shift ([4104da6](https://github.com/auron-labs/blueline/commit/4104da6665dd723b54cadd7c1136f0fff7b3ef82))
* **editor:** show a project rail while the sidebar is collapsed ([ada58e4](https://github.com/auron-labs/blueline/commit/ada58e483235aa51ff490a3fbec071354344aee2))
* **editor:** show a project rail while the sidebar is collapsed ([8120324](https://github.com/auron-labs/blueline/commit/812032459be0d10835f2f54c2bd61c441d3f3d66))
* **editor:** show a screen at all its sizes side by side ([fe1a29c](https://github.com/auron-labs/blueline/commit/fe1a29c3821140b2aeec81b4996f1bd493db30ed))
* **editor:** show a screen at all its sizes side by side ([132f852](https://github.com/auron-labs/blueline/commit/132f852eae7d8c9402dd73239f4ea65f699ffdf1))
* **editor:** view and edit a screen's breakpoints ([671694d](https://github.com/auron-labs/blueline/commit/671694daadc4cec6f943b8def3ade67da607c616))
* **editor:** view and edit a screen's breakpoints ([de81e45](https://github.com/auron-labs/blueline/commit/de81e452c312a56a802b87a720b1e56582f74e61))
* **effects:** add a noise effect for grain textures ([3ad2524](https://github.com/auron-labs/blueline/commit/3ad25243e7b1b24ef66b32f6f1c8f1fa9489c025))
* **export:** report what an SVG export leaves out ([add01db](https://github.com/auron-labs/blueline/commit/add01dbf991ec9ce2911767e43f375075e3fb87d))
* fit auto-height notes to their text ([63da494](https://github.com/auron-labs/blueline/commit/63da494cbd6b5743315997536d2f6876844182d1))
* fit screens to other widths with breakpoints in the adapt pass ([f285482](https://github.com/auron-labs/blueline/commit/f285482ac7e97877d09e3e447777f77345557ad0))
* **import:** read SVG through a shared importer ([b47dbd0](https://github.com/auron-labs/blueline/commit/b47dbd03fe223facf6f4359e9bab2ccd76ebf53a))
* **mcp:** show changed screens after saving designs ([ec4c5fe](https://github.com/auron-labs/blueline/commit/ec4c5fee32d1c72c62feae3e179f089f8ce598bf))
* **present:** add interactive screen links ([2146c46](https://github.com/auron-labs/blueline/commit/2146c463f7055c434b45e786fffe5f6892ff70a6))
* **projects:** watch project folders for changes instead of polling ([d260a05](https://github.com/auron-labs/blueline/commit/d260a054fb61142b5128e8add1f1bbfabdce5f19))
* **tools:** draw, import, place and export artwork ([940a401](https://github.com/auron-labs/blueline/commit/940a401604a4ea86a803c05523b48a643ce53a66))


### Bug Fixes

* **art:** refuse import cycles and scale bound values ([1d0e28d](https://github.com/auron-labs/blueline/commit/1d0e28d0dc0dddfdbbb185e345fd8eb365f243b0))
* **art:** scale placed artwork in the mode it is shown in ([2fa5909](https://github.com/auron-labs/blueline/commit/2fa59096ac72f822ecc0e1ebbd498aa2068bf003))
* **cli:** report a tool call that cannot be encoded instead of sending an empty payload ([fce0135](https://github.com/auron-labs/blueline/commit/fce013570b35b3b759efa717c2b5290f63505511))
* **editor:** an invalid stored pref loads as its default ([5a3aa7d](https://github.com/auron-labs/blueline/commit/5a3aa7dd892e32bfb10759073fe1411de2248432))
* **editor:** clear the badge when a window gains focus ([dd28c28](https://github.com/auron-labs/blueline/commit/dd28c284ec2581ed64d4f74148089a5ddafd0133))
* **editor:** clear the badge when a window gains focus ([#47](https://github.com/auron-labs/blueline/issues/47)) ([118b14f](https://github.com/auron-labs/blueline/commit/118b14f7f7ef4acdb0000e43b9e031ee6841cdee))
* **editor:** commands without keys, menu text commands and palette highlights that match the search ([ddb7c59](https://github.com/auron-labs/blueline/commit/ddb7c590692bc77a749f48cda7747a59dd406e52))
* **editor:** drop the artboard preview caption ([5d7731a](https://github.com/auron-labs/blueline/commit/5d7731a79fb169c64db3b2131fcc3146cb425970))
* **editor:** forget previews of screens whose breakpoints were removed on disk ([0446b12](https://github.com/auron-labs/blueline/commit/0446b12421ca75ab69cdb4d2aa633afce1b86bc1))
* **editor:** go to component selects the component, not an instance placed before it ([aa4c7e8](https://github.com/auron-labs/blueline/commit/aa4c7e8009af05f9d1e0b1456373e8cb82f9620a))
* **editor:** ignore double Shift while recording a shortcut ([afaf646](https://github.com/auron-labs/blueline/commit/afaf646d522de003f3f327b8cdfc1c8bd1a88da3))
* **editor:** ignore double Shift while recording a shortcut ([3c6d43b](https://github.com/auron-labs/blueline/commit/3c6d43b606cc65ef23f9731233929c6164b8d796))
* **editor:** keep the notice's dismiss button inside a narrow canvas ([9544045](https://github.com/auron-labs/blueline/commit/95440456aa58863755b7f7a64f902a6d0b258a0a))
* **editor:** position canvas menu at click ([aa843c9](https://github.com/auron-labs/blueline/commit/aa843c9dcce74bdee91114aa544f6c0fd86f128e))
* **editor:** redraw a step when its call is reclassified or moved under a sub-agent ([0edd07a](https://github.com/auron-labs/blueline/commit/0edd07a2f58bbfb90ef7d4295de8ad1a7ff486fe))
* **editor:** report failed file dialogs, capture reads and relay refusals instead of dropping them ([208c42e](https://github.com/auron-labs/blueline/commit/208c42e9256609a5677a3c58704a9c4f10c4df22))
* **editor:** run global shortcuts through command.do and drop two unused helpers ([940b473](https://github.com/auron-labs/blueline/commit/940b473fef10266af1b195b6b26c946ae68691ea))
* **editor:** show the whole export notice ([4f11618](https://github.com/auron-labs/blueline/commit/4f1161834860e75adb4cd382e2701e56fb4e4f0c))
* **editor:** still report an invalid pref after falling back to its default ([84925f8](https://github.com/auron-labs/blueline/commit/84925f8a9078c87fadd793ad92bd82a5a8cf1e19))
* **editor:** stop version previews and exports crashing the app ([a323c35](https://github.com/auron-labs/blueline/commit/a323c3582bdbe6ab1b38d0530df0fcac47170013))
* **export:** keep nested shadows in SVG and drop shaped spread in HTML ([0760ff2](https://github.com/auron-labs/blueline/commit/0760ff2ac3dae13c941f5591430d3d50ca9a8fdd))
* **export:** make SVG export match the canvas ([cdbd9a4](https://github.com/auron-labs/blueline/commit/cdbd9a48ef5a390e1fd5b60900e532c2a2dada31))
* **export:** write pill corners in SVG as the canvas draws them ([8a1a2f0](https://github.com/auron-labs/blueline/commit/8a1a2f0d43c5d05f67529f89d5dd18b91753297d))
* **export:** write shadows and layer blur in SVG ([42428f6](https://github.com/auron-labs/blueline/commit/42428f6b7b310bd2e8226d8126e359794fd97baf))
* **gitrepo:** a repository the process may not read has no branch ([81b41d6](https://github.com/auron-labs/blueline/commit/81b41d6aac7413e7437fa7bf697ce6a47ef3b540))
* **implementation:** read a linked worktree's own code ([cea8f16](https://github.com/auron-labs/blueline/commit/cea8f1692f64f72f4bc3ab8616bd4468bdc85b69))
* **implementation:** read a linked worktree's own code ([#46](https://github.com/auron-labs/blueline/issues/46)) ([ff01148](https://github.com/auron-labs/blueline/commit/ff01148cc4fe7013215bcc6b425ab8637d18d18e))
* **import:** bound the cost of hostile SVG and report what differs ([1ae2f21](https://github.com/auron-labs/blueline/commit/1ae2f2191cafbf07577c7ea9d4a2f79e7de9ddf5))
* one-line script errors, one fetch per font family, and narrower exports ([6df19f4](https://github.com/auron-labs/blueline/commit/6df19f4b820d63b4bfbf99f6ceba5f5df2e8a112))
* print agent calls without an ID, register a cached font family once, tighten the key file first ([2515e6a](https://github.com/auron-labs/blueline/commit/2515e6a67c61dd0112fdcda773cd1fcd991821c8))
* private pairing keys, both errors from a failed agent save, and no unread tool fields ([1228a01](https://github.com/auron-labs/blueline/commit/1228a019c466d6a7d99e4acce7e5c7230bc1d9a6))
* **render:** cast shadows from what a layer paints ([17f9579](https://github.com/auron-labs/blueline/commit/17f957913296807ecd385a11a4814390d21bd580))
* **render:** keep grain inside long layers and steady between repaints ([317e7e5](https://github.com/auron-labs/blueline/commit/317e7e5bf9734003dfcb96ffc0e49f6df017fc0e))
* **render:** keep small blurs sharp on large shadowed layers ([0019550](https://github.com/auron-labs/blueline/commit/00195503d6e10efe95e1c8b708f5cc8cb99cf987))
* **render:** make shaped shadows safe in parallel exports and cheaper ([f8ebf13](https://github.com/auron-labs/blueline/commit/f8ebf1390e2f5e485dae7ad6ad7b1167bb3a48fa))
* **render:** read a quarter-turned layer's grain mask on the pixel grid ([d8f0749](https://github.com/auron-labs/blueline/commit/d8f0749de474ecd12ec9de5a950e24e18c9f193e))
* **render:** read compact SVG path data and honour a path's view box everywhere ([5789083](https://github.com/auron-labs/blueline/commit/57890837206e7d362546b64ef6296f7cce4f36c9))
* **render:** turn a frame's clip with the frame ([4d7ec33](https://github.com/auron-labs/blueline/commit/4d7ec33bbdcb51b50f1389c9b74c33229fc6f636))
* **render:** work shaped shadows out at the paint's full density ([e0f3550](https://github.com/auron-labs/blueline/commit/e0f3550edc28dc5fc70b985e64e854b1dec223dc))
* **render:** wrap text holding characters outside the basic plane ([06c7145](https://github.com/auron-labs/blueline/commit/06c71455abb5b29d35b4a187f87ac7c66cbe9197))
* round, sort and seed through the shared helpers and the standard library ([e91db48](https://github.com/auron-labs/blueline/commit/e91db484515728099336656aa47fcbb3428ea11d))
* say when a build cannot report crashes ([c380811](https://github.com/auron-labs/blueline/commit/c3808115d9faf22741d607e9ef8050231c04875a))
* **session:** report a failed copy as HTML; place text ranges by line offsets ([f3ecbf9](https://github.com/auron-labs/blueline/commit/f3ecbf936e26b5dd8390e9645cbe3bd82c4d8f78))
* **toolhost:** keep the app responsive while a screenshot renders ([2f8fcde](https://github.com/auron-labs/blueline/commit/2f8fcde1a2269c075f7ec487bff007de97e002a4))
* **toolhost:** keep the app responsive while a screenshot renders ([eef69c1](https://github.com/auron-labs/blueline/commit/eef69c1bc8effc497dec1e5b1ac95a92f736f87b))
* **tools:** find designs placing artwork without loading them ([384cd63](https://github.com/auron-labs/blueline/commit/384cd639b905f2f42ad0e6d68e0ec650f6f9bf62))
* **tools:** keep designs that place artwork usable ([81b2b2e](https://github.com/auron-labs/blueline/commit/81b2b2ea87305ab9f753becf682f71f35809364f))
* **webapp:** keep browser file calls inside their root with os.Root ([2b37d14](https://github.com/auron-labs/blueline/commit/2b37d1457c1c203991d8a0abae00ce2b57282a52))
* **webapp:** refuse links from a tab to files outside its roots ([0ce6be0](https://github.com/auron-labs/blueline/commit/0ce6be0d4c1cd9f798d2153cfc3e2a6fc3315c41))


### Performance Improvements

* **ble:** record instance writes only for artwork ([98f7fff](https://github.com/auron-labs/blueline/commit/98f7fff93d830747cda1202ea8733c170478ca48))
* **session:** encode exports in bands while they are still painting ([8dcf8b3](https://github.com/auron-labs/blueline/commit/8dcf8b3a734d99503ddc2eb2ff6a0ab3b0b455ce))
* speed up document decode, layout, rendering and checks ([5f9efb8](https://github.com/auron-labs/blueline/commit/5f9efb88cb2cfbce2d00afb10b7d4a63e1dc6f37))

## [0.5.0](https://github.com/auron-labs/blueline/compare/v0.4.0...v0.5.0) (2026-12-13)


### ⚠ BREAKING CHANGES

* replace the project rail and design tabs with a navigator sidebar
* remove the project to do list

### Features

* add a command palette for opening projects and files ([d420ba3](https://github.com/auron-labs/blueline/commit/d420ba378a085f0f913747c51e39e94330fbc2bc))
* add a design system inspector and rendered guidance overview ([697fdf2](https://github.com/auron-labs/blueline/commit/697fdf2fb6a2d0ed2c2c8157e970ef7cf95b5906))
* **agent:** add focused references for individual screen types ([2f8f704](https://github.com/auron-labs/blueline/commit/2f8f704b198d3d297ae7d3d685d228761098ed31))
* **agent:** cap the Claude conversation window so long designs compact ([43037d4](https://github.com/auron-labs/blueline/commit/43037d435f2266d6705e1979c4eed7e3659bacf1))
* **agent:** critique representative screens before extending designs ([bf1880d](https://github.com/auron-labs/blueline/commit/bf1880d77375f1d90890240a40a1ca28f998abe3))
* **agent:** make visual direction deals optional ([40a9bae](https://github.com/auron-labs/blueline/commit/40a9bae189d655c94e3464e9a317ab55b056057a))
* **agent:** refine design tools and skill guidance ([58b0ec3](https://github.com/auron-labs/blueline/commit/58b0ec3436b126e4f7b49bdc58fef4af336c8bae))
* **agent:** show the CLI's output when it exits before finishing a turn ([ab2a560](https://github.com/auron-labs/blueline/commit/ab2a560f0be37d69085ab619f95496739aec3c01))
* **agent:** turn off Claude Code auto-memory for Blueline sessions ([1de2394](https://github.com/auron-labs/blueline/commit/1de23947de54ca2b4cc35180f40a0e2f1505c612))
* ask for agent permissions inline with turn-scoped allow and a live bar ([1c801ce](https://github.com/auron-labs/blueline/commit/1c801ce1553716eceff7e63ead4e74af83eb305f))
* **check:** report patterns that make a design look generated ([5bee46b](https://github.com/auron-labs/blueline/commit/5bee46b33faf5a1d4d51b6ad9e0b489cf7c0af60))
* **cli:** add eval command to measure how alike agent designs look ([ef639a4](https://github.com/auron-labs/blueline/commit/ef639a405169c35e7ccab19bdd821b00a1cd5e7b))
* **cli:** measure eval runs again and count advisory findings ([63aa621](https://github.com/auron-labs/blueline/commit/63aa6219cf5160b71c0239406569a3cf427c072f))
* **editor:** label sections and derive their bounds from members ([dc2eb4f](https://github.com/auron-labs/blueline/commit/dc2eb4f7a691cadc83ca3a9b48d46b3b482f843a))
* **editor:** offer design passes in the / menu and the canvas menu ([4c3a8b4](https://github.com/auron-labs/blueline/commit/4c3a8b4ea19709b60920d46795e6dbc93d1cc561))
* **editor:** start a new design system from a starter look ([7949cab](https://github.com/auron-labs/blueline/commit/7949cab7fdc8d6d433d22ab17d1deeb71317a2e9))
* **eval:** add seeded quality briefs and blind PNG review ([7a051d5](https://github.com/auron-labs/blueline/commit/7a051d5e5baf52e138fe933b92a48753a2a6551b))
* **extension:** add keyboard shortcuts and toolbar icons ([f6a1bea](https://github.com/auron-labs/blueline/commit/f6a1bea37dfcb51c79aab2ae05c1067e4426ba76))
* find text on the canvas ([bfd5008](https://github.com/auron-labs/blueline/commit/bfd50088a0740b545d0d9f09d8a06339272ae54b))
* group design issues by cause with bulk fixes ([ddaa6a7](https://github.com/auron-labs/blueline/commit/ddaa6a773aef871a823a6fd3d8967e5b70344dcc))
* group the skills menu and add a text send button ([1de4702](https://github.com/auron-labs/blueline/commit/1de4702379e9e5cc70903106612070f294f4e807))
* **import:** capture measured flex gaps and computed colour formats ([d3b9014](https://github.com/auron-labs/blueline/commit/d3b9014d7651a5d72fd94a2836f7ae17af7275b2))
* improve skill quality ([d1452e9](https://github.com/auron-labs/blueline/commit/d1452e97343f5caef190abcd74dd6bac8bac10e8))
* lay out design system typography and components compactly ([825f160](https://github.com/auron-labs/blueline/commit/825f160c4466cbc2fb1468c2eb105460efb08b2f))
* leave labelled picture slots for images an agent cannot supply ([07dc5a4](https://github.com/auron-labs/blueline/commit/07dc5a436a5d754ea27efb319b02465933c60356))
* let agents fill pictures with freely licensed photos ([66f7123](https://github.com/auron-labs/blueline/commit/66f7123139c137313b6b6d0b37c11df54b84df78))
* **looks:** ship six starter looks agents can copy into a project ([66d82e7](https://github.com/auron-labs/blueline/commit/66d82e7e52b8c06129a07aa57a0e7edd7d1d2bfa))
* manage the design system from the design settings panel ([5c9769c](https://github.com/auron-labs/blueline/commit/5c9769cc2727e70e4baa7d5d503e52d015f840c5))
* move design system sections into tabs with header actions ([d17942d](https://github.com/auron-labs/blueline/commit/d17942da28820e7d5b88ee083ce7cb089bc293d9))
* move export and present to the inspector footer ([660d9f6](https://github.com/auron-labs/blueline/commit/660d9f61d93ed48d7a05a726ed1fe0585d277d98))
* outline the screens an agent turn changed ([7001dda](https://github.com/auron-labs/blueline/commit/7001ddaebf5e26310603ac8f20254d4effe82142))
* place canvas labels by zoom level without overlaps ([3c26734](https://github.com/auron-labs/blueline/commit/3c26734551aa121e9d41ea2adfa1e168d53a2d0b))
* redesign Home as a project table with status and branch ([88617ab](https://github.com/auron-labs/blueline/commit/88617ab2b4166fa52f3c27f65156671aecb42caf))
* regroup the properties inspector and edit paint in a popover ([05a6e0a](https://github.com/auron-labs/blueline/commit/05a6e0a306f651b5e718d90d22e3dd5f02e31474))
* remove the project to do list ([500635e](https://github.com/auron-labs/blueline/commit/500635e1ba3ed41d9ca75fb34378ddc371093aba))
* replace the project rail and design tabs with a navigator sidebar ([8341f2e](https://github.com/auron-labs/blueline/commit/8341f2e48ad725fe78c417060f8f7247135fe90e))
* report slow frames and trace operations to Sentry ([c549c5c](https://github.com/auron-labs/blueline/commit/c549c5ce80b872a24c865856722d9a9a740da9a5))
* restyle Settings and the browser pane ([eb52120](https://github.com/auron-labs/blueline/commit/eb52120a8f2dfe3f55d633a398bbf64c56a2a255))
* search the sidebar tree and manage design folders from it ([5e281f8](https://github.com/auron-labs/blueline/commit/5e281f814af335f383f005c93ba6e4585382e3ce))
* show a breadcrumb header and title bars beside the sidebar ([5070830](https://github.com/auron-labs/blueline/commit/5070830ad83bb43086b17859a0594ea6a811a4ad))
* show agent turns as a timeline with openable sub-agent lanes ([11b9824](https://github.com/auron-labs/blueline/commit/11b9824ec29ed62481139b83a2378d3e0a7b543d))
* show design system colours and spacing as tables ([285a87c](https://github.com/auron-labs/blueline/commit/285a87ce557f93fe2a2f729e3f8e09be686172bc))
* show version history in a popover under the History button ([750955d](https://github.com/auron-labs/blueline/commit/750955d04d50a6f7280a60b38196e5fa097d57bb))
* support designs in .blueline subfolders ([315dacc](https://github.com/auron-labs/blueline/commit/315daccc095902f0c085601d5f7d8059840964ac))
* **toolhost:** add deal_direction tool ([3259d90](https://github.com/auron-labs/blueline/commit/3259d909eaf31d66fe2d085580b1cd3421dd113e))
* **toolhost:** fit default screenshots to 1024 pixels ([4836c64](https://github.com/auron-labs/blueline/commit/4836c64292de9508ef6326a4ca8b4221694b2f45))
* **toolhost:** render get_screenshot in a chosen mode ([3766bdb](https://github.com/auron-labs/blueline/commit/3766bdba4b89893806cfbb069a522abe964336d8))
* **toolhost:** return changed entries from update_design_system and add get_style sections ([2fd44c3](https://github.com/auron-labs/blueline/commit/2fd44c35368032649184177d7a373183bd29442f))
* **toolhost:** scope check_design to nodes and cap its findings ([5a8e621](https://github.com/auron-labs/blueline/commit/5a8e62135edaac957cd8bb9773fcb906e7f6dfd4))
* **toolhost:** stamp several nodes with one mark_implemented call ([157ff3f](https://github.com/auron-labs/blueline/commit/157ff3f3c3ca0349ec302fad85851dcda1e60084))


### Bug Fixes

* **agent:** review design advisories in context ([3e6ef7e](https://github.com/auron-labs/blueline/commit/3e6ef7e663a5500a9d50f30cb100852a475e1b80))
* **ble:** report warm-default on dark warm pages ([1cbc240](https://github.com/auron-labs/blueline/commit/1cbc24078a6d599f0de83155dca3a5145311f79a))
* decode WebP and BMP images ([7b3e141](https://github.com/auron-labs/blueline/commit/7b3e14182af0f9f82c396bee7f23a4ceb242a71c))
* **editor:** fit a design opened empty once content arrives out of sight ([82c3476](https://github.com/auron-labs/blueline/commit/82c34768902fa81d4075df4142cd3ae61a99d0d9))
* **editor:** keep the highlighted / menu row in view ([dd15e14](https://github.com/auron-labs/blueline/commit/dd15e14c2ffa9d69b08616133d8fe3c619735cb0))
* **find_image:** accept WebP and drop credits for replaced pictures ([b090c86](https://github.com/auron-labs/blueline/commit/b090c866b5b0d08fcc28346e87fb5ed1aa34edc9))
* **find_image:** fill picture slots inside component instances ([8e08ce8](https://github.com/auron-labs/blueline/commit/8e08ce8adc61e640fe7f6713261aa73080bd64de))
* **fonts:** resolve variable font families to their plain name ([61d014d](https://github.com/auron-labs/blueline/commit/61d014dbdd1bc85104623718cdc04798bf98d146))
* keep older versions working after a design or folder moves ([549a2a0](https://github.com/auron-labs/blueline/commit/549a2a0361f4080d8068cdd62c4330bddfc92737))
* key text sizes by line height and live feed rows by their text ([a28b7c7](https://github.com/auron-labs/blueline/commit/a28b7c702841bfd295f0764612f91cd63bee9eef))
* **layout:** size fit-height frames for the text they wrap ([78ad52d](https://github.com/auron-labs/blueline/commit/78ad52df29c8a3ab2bbd7310aef958da1d26a15f))
* **projects:** skip a .git folder without HEAD when reading the branch ([5488d6d](https://github.com/auron-labs/blueline/commit/5488d6dce478f8e428664bf67cf718a0a972cd55))


### Performance Improvements

* **ble:** fit only the sections an edit can move ([7416e63](https://github.com/auron-labs/blueline/commit/7416e63e45825d830602ffc240442774e4f3e4b3))
* **ble:** remember canonical document paths briefly ([0c03cc9](https://github.com/auron-labs/blueline/commit/0c03cc940fa155900f695f5e7c8601d962b0d655))
* **ble:** reuse token suggestions within a design check ([0602ffe](https://github.com/auron-labs/blueline/commit/0602ffef2ddf18900a6cc04a7cd1b46f73765656))
* **ble:** walk bound values without copying them ([2505083](https://github.com/auron-labs/blueline/commit/25050830c3a226ab36e5673533c499fde43a870a))
* cut editor lag and show agent turns that fail ([e121bc8](https://github.com/auron-labs/blueline/commit/e121bc8838c7fa010bf72458c9623cee8742f10b))
* **editor:** check the design after the frame that shows a change ([717819b](https://github.com/auron-labs/blueline/commit/717819b57fbc4958bd02fddd7d5c78a44c3a3753))
* **editor:** check the design in the frame after the one that shows it ([5eea712](https://github.com/auron-labs/blueline/commit/5eea71236dd7c6e59744396dab699ef826b8ace9))
* **editor:** hold the design check until edits pause ([883c1de](https://github.com/auron-labs/blueline/commit/883c1def23396c7fc96d7bc2d9ab6855e2deb9f8))
* **editor:** measure text before the first layout of an opened design ([141175a](https://github.com/auron-labs/blueline/commit/141175a909e4a899d2c7260bad3bcab0ccbfa482))
* **editor:** remake only the live feed rows that changed ([993f765](https://github.com/auron-labs/blueline/commit/993f765ef682ce75ab5e1a9ea11ff9391b46cb81))
* lay out again only the layers that use an edited component ([8355d92](https://github.com/auron-labs/blueline/commit/8355d9225e6c13b1a9b07b12669e6e78824cbe78))
* **render:** keep zoom-sized labels out of the text size cache ([1a812f0](https://github.com/auron-labs/blueline/commit/1a812f053bfbff46f2d3ef44514a03e9a2c26fcf))
* **render:** remember text sizes between layouts ([dc8ccf2](https://github.com/auron-labs/blueline/commit/dc8ccf2d38286f71d0926d65db7ea85c27890f2f))
* reuse the opened design's text for its history and on reload ([1bbcce9](https://github.com/auron-labs/blueline/commit/1bbcce96ba7605dcaae1a800304179caf1fecd7b))
* serialize an opened design while it is read ([72dd2d4](https://github.com/auron-labs/blueline/commit/72dd2d499025c8f0745224afa312862e9f62c71c))
* **toolhost:** reuse layouts and the id allocator within an execute call ([0bee5f6](https://github.com/auron-labs/blueline/commit/0bee5f60e40eb0feb6d94688520834265e1c2006))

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
