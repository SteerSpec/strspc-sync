# Changelog

## [1.0.0](https://github.com/SteerSpec/strspc-sync/compare/v0.5.0...v1.0.0) (2026-12-17)


### ⚠ BREAKING CHANGES

* **config:** a template variable no longer beats an override variable of the same name: the override wins. Configs that set both include and exclude template lists on one override, or name an unknown template ID in them, now fail to load.

### Features

* **config:** kebab override keys, override-wins variables, reject bad overrides ([#319](https://github.com/SteerSpec/strspc-sync/issues/319)) ([2743a51](https://github.com/SteerSpec/strspc-sync/commit/2743a511613b1d57324cce0de5fbb97500b52ebf))


### Documentation

* **rules:** specify every steerspec-sync.yml key in SYNCCFG ([#318](https://github.com/SteerSpec/strspc-sync/issues/318)) ([eb1010b](https://github.com/SteerSpec/strspc-sync/commit/eb1010b63e9a8c68d02158d9c096f6c487dd624c))


### Miscellaneous

* release 1.0.0 ([#332](https://github.com/SteerSpec/strspc-sync/issues/332)) ([a0c6699](https://github.com/SteerSpec/strspc-sync/commit/a0c669923e5f9930cea761b5d0460f44cd75c96c)), closes [#192](https://github.com/SteerSpec/strspc-sync/issues/192)

## [0.5.0](https://github.com/SteerSpec/strspc-sync/compare/v0.4.5...v0.5.0) (2026-12-11)


### ⚠ BREAKING CHANGES

* **config:** a config whose top-level version is not a full semver, such as "1.0", now fails to load. Use "1.0.0".

### Features

* **sync:** option to open one pull request per repository (sync.pr-grouping: repo) ([#289](https://github.com/SteerSpec/strspc-sync/issues/289)) ([36149bb](https://github.com/SteerSpec/strspc-sync/commit/36149bb1e00e1079d989555339228adfec235a40))


### Bug Fixes

* close the code gaps blocking ten [#147](https://github.com/SteerSpec/strspc-sync/issues/147) rules ([#200](https://github.com/SteerSpec/strspc-sync/issues/200)) ([519371f](https://github.com/SteerSpec/strspc-sync/commit/519371f513b092d223ecc63112e7bceef53ce7a7))
* **config:** reject leading zeros in semver versions ([#213](https://github.com/SteerSpec/strspc-sync/issues/213)) ([8d47d09](https://github.com/SteerSpec/strspc-sync/commit/8d47d0909cb6755d4bd76243ff20d0694ec481fa))
* **config:** validate template sources and destinations as repository-relative paths ([#238](https://github.com/SteerSpec/strspc-sync/issues/238)) ([4823e5b](https://github.com/SteerSpec/strspc-sync/commit/4823e5b6f6cfb8b2990c1ba53a9567c64b9d3e47)), closes [#237](https://github.com/SteerSpec/strspc-sync/issues/237)
* **config:** validate the top-level version as a semver ([#194](https://github.com/SteerSpec/strspc-sync/issues/194)) ([f353603](https://github.com/SteerSpec/strspc-sync/commit/f35360337ff47d0cba68635d34be06bd347818e7)), closes [#175](https://github.com/SteerSpec/strspc-sync/issues/175)
* **conflict:** compare duplicate skills by destination path, not bare filename ([#249](https://github.com/SteerSpec/strspc-sync/issues/249)) ([14afdc1](https://github.com/SteerSpec/strspc-sync/commit/14afdc13fcb9d623bb8d689a632236ad336b658e))
* **conflict:** detect unmanaged files under .claude/ in tier 1 ([#251](https://github.com/SteerSpec/strspc-sync/issues/251)) ([fb6602a](https://github.com/SteerSpec/strspc-sync/commit/fb6602a39fc861958a04be00c914e1c72adf2fb8))
* **conflict:** file conflict issues in the central repository above a severity threshold ([#275](https://github.com/SteerSpec/strspc-sync/issues/275)) ([a1cacfa](https://github.com/SteerSpec/strspc-sync/commit/a1cacfabf087f9b08709775a3f829d4d6d4b6aeb))
* **conflict:** report managed-section edits as manual-override ([#273](https://github.com/SteerSpec/strspc-sync/issues/273)) ([3e673de](https://github.com/SteerSpec/strspc-sync/commit/3e673de2cf8a4098441b58a932bc64d461606492))
* **conflict:** validate conflict types and list duplicate-skill repositories separately ([#272](https://github.com/SteerSpec/strspc-sync/issues/272)) ([69fe603](https://github.com/SteerSpec/strspc-sync/commit/69fe60387d7b6c5bbcd7901bd0d79e17bf0b0e3d))
* fail sync and conflict when targets resolve to no repository ([#232](https://github.com/SteerSpec/strspc-sync/issues/232)) ([2d99307](https://github.com/SteerSpec/strspc-sync/commit/2d99307e1f3fef0d4f9a10fd4af777443d920447)), closes [#231](https://github.com/SteerSpec/strspc-sync/issues/231)
* **filter:** one comma-separated glob list for target-filter and template-filter ([#193](https://github.com/SteerSpec/strspc-sync/issues/193)) ([0786720](https://github.com/SteerSpec/strspc-sync/commit/07867201ed746abcb7c2a153bdcb1f49c678f005)), closes [#171](https://github.com/SteerSpec/strspc-sync/issues/171)
* **github:** case-insensitive label trust, keep GitHub's message after retries ([#202](https://github.com/SteerSpec/strspc-sync/issues/202)) ([e2d71ad](https://github.com/SteerSpec/strspc-sync/commit/e2d71ad036f48fce3a66621e4c1c13e24d8e65ef))
* **github:** retry rate limits in the GitHub App token exchange ([#206](https://github.com/SteerSpec/strspc-sync/issues/206)) ([a0be34b](https://github.com/SteerSpec/strspc-sync/commit/a0be34bc155fad8f705d7223053d2f0ba2ddd095)), closes [#205](https://github.com/SteerSpec/strspc-sync/issues/205)
* **monitor:** close duplicate open drift issues for a repository and template ([#258](https://github.com/SteerSpec/strspc-sync/issues/258)) ([0f63a74](https://github.com/SteerSpec/strspc-sync/commit/0f63a744ff46f54ce4c5ea97a107ef96cce1d3e7))
* **sync:** give the sync run trigger a type with its three values ([#271](https://github.com/SteerSpec/strspc-sync/issues/271)) ([027418b](https://github.com/SteerSpec/strspc-sync/commit/027418bb5f6919cb4f24c0a8d400f9b298e8021c))
* **sync:** leave the recorded PR status alone in a dry run on hash skip ([#310](https://github.com/SteerSpec/strspc-sync/issues/310)) ([a694ad6](https://github.com/SteerSpec/strspc-sync/commit/a694ad6ef7c266d58af81141289e626a429cb711)), closes [#308](https://github.com/SteerSpec/strspc-sync/issues/308)
* **sync:** report label failures and re-label unlabeled sync PRs ([#236](https://github.com/SteerSpec/strspc-sync/issues/236)) ([4bde809](https://github.com/SteerSpec/strspc-sync/commit/4bde8090215d19a414aa29343a5ab70f836f6878))


### Documentation

* define the 1.0 compatibility policy ([#195](https://github.com/SteerSpec/strspc-sync/issues/195)) ([980c66b](https://github.com/SteerSpec/strspc-sync/commit/980c66ba303df06df256e74521efcaa48b29570e))
* explain one PR per template per repo and how to merge sync PRs ([#283](https://github.com/SteerSpec/strspc-sync/issues/283)) ([3f162d7](https://github.com/SteerSpec/strspc-sync/commit/3f162d7c0f673ba3405cad5f51334873e5b8c011))

## [0.4.5](https://github.com/SteerSpec/strspc-sync/compare/v0.4.4...v0.4.5) (2026-11-08)


### Bug Fixes

* **action:** download the darwin .zip on macOS runners ([#179](https://github.com/SteerSpec/strspc-sync/issues/179)) ([f812e09](https://github.com/SteerSpec/strspc-sync/commit/f812e097ae6f4b28027ab61c89eaccf0b6abc6ca))
* **action:** give the conflict action its summary and report outputs ([#180](https://github.com/SteerSpec/strspc-sync/issues/180)) ([d40eae6](https://github.com/SteerSpec/strspc-sync/commit/d40eae6d15c185f99d395dc805575a12d0e74f7b)), closes [#172](https://github.com/SteerSpec/strspc-sync/issues/172)
* **conflict:** scan configured targets so unmanaged files are found ([#181](https://github.com/SteerSpec/strspc-sync/issues/181)) ([04baf4b](https://github.com/SteerSpec/strspc-sync/commit/04baf4b6696fce720395451e73230df935f6f8b8))
* **monitor:** keep First Detected, link the PR in its repo, stamp UTC ([#182](https://github.com/SteerSpec/strspc-sync/issues/182)) ([b86e7cc](https://github.com/SteerSpec/strspc-sync/commit/b86e7cc601353ae050a10369a92d92b6784579ef)), closes [#173](https://github.com/SteerSpec/strspc-sync/issues/173)

## [0.4.4](https://github.com/SteerSpec/strspc-sync/compare/v0.4.3...v0.4.4) (2026-11-08)


### Bug Fixes

* **conflict:** resolve CLAUDE.md references as written and skip globs ([#164](https://github.com/SteerSpec/strspc-sync/issues/164)) ([20e4bfd](https://github.com/SteerSpec/strspc-sync/commit/20e4bfd42a947d55dd87c5fed42a9d665660b4db))
* **drift:** compare only the managed sections of marker-strategy files ([#165](https://github.com/SteerSpec/strspc-sync/issues/165)) ([502608d](https://github.com/SteerSpec/strspc-sync/commit/502608d863e5d75f25b62d51bb53c2ce99a648d9))
* **sync:** delete the empty sync branch after a failed write; explain a rejected state write ([#166](https://github.com/SteerSpec/strspc-sync/issues/166)) ([fa56d22](https://github.com/SteerSpec/strspc-sync/commit/fa56d2218005698e326f7380154dc5d75312c204))

## [0.4.3](https://github.com/SteerSpec/strspc-sync/compare/v0.4.2...v0.4.3) (2026-11-07)


### Bug Fixes

* **sync:** commit through GraphQL so token auth passes Signed Commit rulesets ([bd5e967](https://github.com/SteerSpec/strspc-sync/commit/bd5e967ec2d45cad1b26a31b1b3c436fa5f5bb63))
* **sync:** commit through GraphQL so token auth passes Signed Commit rulesets ([f7a9a1c](https://github.com/SteerSpec/strspc-sync/commit/f7a9a1cac181bec367cab6642d896a48f8d18139)), closes [#126](https://github.com/SteerSpec/strspc-sync/issues/126)
* **sync:** stop when the sync-branch read fails for a reason other than 404 ([4abc4e5](https://github.com/SteerSpec/strspc-sync/commit/4abc4e521ea128901202c94a604748ee0a3bb695)), closes [#126](https://github.com/SteerSpec/strspc-sync/issues/126)


### Documentation

* **readme:** center the header like the other SteerSpec repos ([f16de2b](https://github.com/SteerSpec/strspc-sync/commit/f16de2bfa7b05cc9cf1fb62ee678527ea674a216))
* **readme:** center the header like the other SteerSpec repos ([b79a142](https://github.com/SteerSpec/strspc-sync/commit/b79a1422ef62d517cfe8059012369c4eddca4a5e))

## [0.4.2](https://github.com/SteerSpec/strspc-sync/compare/v0.4.1...v0.4.2) (2026-11-06)


### Documentation

* address review (copyright appendix, action pins, force wording, conflict outputs) ([aee28a1](https://github.com/SteerSpec/strspc-sync/commit/aee28a1735a2857a81c867f476e5fb2175f3226f))
* name Consulare in NOTICE, link it from Governance, add tagged source links ([1cde013](https://github.com/SteerSpec/strspc-sync/commit/1cde0135c4a2bb29c5e727cd8320297970a9647a))
* qualify when a sync pull request opens ([05545f3](https://github.com/SteerSpec/strspc-sync/commit/05545f307de3e8329d07348d88f51b79c843a1b6))
* **readme:** add logo, state the licence once ([09336cf](https://github.com/SteerSpec/strspc-sync/commit/09336cfc29e394ebe9623fe20aaadfb5d083bfc5))
* **readme:** align with README and BRAND rules, refresh pins to v0.4.1 ([0b0433a](https://github.com/SteerSpec/strspc-sync/commit/0b0433ad3ad1eb91a6ea4d42e29a7ae870aa4e7e))
* **readme:** drop version prose, move auth detail to docs, sharpen wording ([c99b2c1](https://github.com/SteerSpec/strspc-sync/commit/c99b2c1f37927156311f44df4b7120d93b9f0839))
* **readme:** move reference content to docs/ and align with README rules ([b1dd1b4](https://github.com/SteerSpec/strspc-sync/commit/b1dd1b4a58b3f8041c51386415c4efb5eacb68c6))
* **readme:** move reference content to docs/, add governance, drop Go badge ([5d4d13d](https://github.com/SteerSpec/strspc-sync/commit/5d4d13d0bfad16b0c9afe9a25653246678133f7a))
* **readme:** order security before community, drop unmeasured claim, palette logo colour ([d901f3f](https://github.com/SteerSpec/strspc-sync/commit/d901f3fc75d57c4e2c33282a454e24d6d7dd135f))
* **readme:** qualify approval, check and force-push claims ([2c09f2b](https://github.com/SteerSpec/strspc-sync/commit/2c09f2b28fcbc8652065a13416ffd182dce35f51))
* **readme:** rewrap long lines ([10a423a](https://github.com/SteerSpec/strspc-sync/commit/10a423abd6051a71f24c5d04570a6dff9deff7ce))
* show the transparent logo ([4609e46](https://github.com/SteerSpec/strspc-sync/commit/4609e4645563fa8a4186a10e5fc829b646b69e81))
* tighten sync-flow wording, link CI workflow at v0.4.1 ([19e03d2](https://github.com/SteerSpec/strspc-sync/commit/19e03d2f46e29f27d038aa586499761286c657a0))
* wrap long line ([abd5708](https://github.com/SteerSpec/strspc-sync/commit/abd570822ea19c429330a19b51eb0428c0ba3a29))
* wrap long lines, drop the platform claim, list the conflict summary output ([9cab316](https://github.com/SteerSpec/strspc-sync/commit/9cab316225aaa19c94d9fe8892d55b9e0ecc3fa4))

## [0.4.1](https://github.com/SteerSpec/strspc-sync/compare/v0.4.0...v0.4.1) (2026-11-01)


### Bug Fixes

* **rules:** move inline examples into example notes ([7b79877](https://github.com/SteerSpec/strspc-sync/commit/7b79877b7c19051b1581f5c66fff4c3b82eaec06))
* **rules:** move inline examples into example notes ([56f4891](https://github.com/SteerSpec/strspc-sync/commit/56f4891c0a4b4393d371d7b2b1b3b424b9e02144))

## [0.4.0](https://github.com/SteerSpec/strspc-sync/compare/v0.3.0...v0.4.0) (2026-10-30)


### Features

* **e2e:** add the e2e test harness (GH [#99](https://github.com/SteerSpec/strspc-sync/issues/99)) ([4d700c3](https://github.com/SteerSpec/strspc-sync/commit/4d700c32cd077de1eddc40cbe9c54f58fc7e2ba3))


### Bug Fixes

* **action:** pass inputs to strspc as quoted arguments, not shell text ([a23af57](https://github.com/SteerSpec/strspc-sync/commit/a23af577e9464367787b0023e846499036f7c480))
* **action:** pass inputs to strspc as quoted arguments, not shell text ([e92c00c](https://github.com/SteerSpec/strspc-sync/commit/e92c00c24859bf66da1554cc2ce20c84d68bd83e))
* **e2e:** address Copilot review of wave 1 (GH [#99](https://github.com/SteerSpec/strspc-sync/issues/99)) ([d3bb6b3](https://github.com/SteerSpec/strspc-sync/commit/d3bb6b39223d5eb3a73935a526a98093487c468a))
* **e2e:** apply E2E_ORG to the org_name variable (GH [#99](https://github.com/SteerSpec/strspc-sync/issues/99)) ([4460aba](https://github.com/SteerSpec/strspc-sync/commit/4460aba36d8208513887d223a06d768942163980))
* **e2e:** delete files with a signed GraphQL commit (GH [#99](https://github.com/SteerSpec/strspc-sync/issues/99)) ([7f153eb](https://github.com/SteerSpec/strspc-sync/commit/7f153eb2c724fa4675a68d31d5d51ade3640d71c))
* **e2e:** delete files with a signed GraphQL commit (GH [#99](https://github.com/SteerSpec/strspc-sync/issues/99)) ([0d7d1af](https://github.com/SteerSpec/strspc-sync/commit/0d7d1af25e349578213c75808563cead02a2cbd5))
* **e2e:** fail on missing secrets, confirm 422 branch deletes, probe at the deadline (GH [#99](https://github.com/SteerSpec/strspc-sync/issues/99)) ([239835d](https://github.com/SteerSpec/strspc-sync/commit/239835df30658c35acc7541da007cdf40ed0047c))
* **e2e:** give each test its own run prefix (GH [#99](https://github.com/SteerSpec/strspc-sync/issues/99)) ([b193524](https://github.com/SteerSpec/strspc-sync/commit/b1935248c1ab5b819f15acedc1b8b112f913f636))
* **e2e:** reset state and sweep labelled issues at cleanup (GH [#99](https://github.com/SteerSpec/strspc-sync/issues/99)) ([a6a2dd5](https://github.com/SteerSpec/strspc-sync/commit/a6a2dd50876bd1aa526341dd48bfaad3a9ae0625))
* **e2e:** scope the symlink test's PR check to its own prefix (GH [#99](https://github.com/SteerSpec/strspc-sync/issues/99)) ([ec9b184](https://github.com/SteerSpec/strspc-sync/commit/ec9b1840f2761ef31644d576f8047f8308a3b652))


### Documentation

* **e2e:** record the live runs and the mutation check (GH [#99](https://github.com/SteerSpec/strspc-sync/issues/99)) ([a84b2d2](https://github.com/SteerSpec/strspc-sync/commit/a84b2d2fc00c2bf792d54efec25de0fb9e8aaa35))
* **e2e:** record the live runs and the mutation check (GH [#99](https://github.com/SteerSpec/strspc-sync/issues/99)) ([7595ada](https://github.com/SteerSpec/strspc-sync/commit/7595adab1eac1f2c0d22ff6d6b03190ebf93857c))
* **e2e:** the green run passed 10 scenarios, not 9 (GH [#99](https://github.com/SteerSpec/strspc-sync/issues/99)) ([8575e36](https://github.com/SteerSpec/strspc-sync/commit/8575e36a0467cd719e9f05dcf21498a5854cd65e))
* fix markdownlint MD060 table style ([75a58da](https://github.com/SteerSpec/strspc-sync/commit/75a58da68caaafd083fbd713e054a87b9551ce8d))
* use compact table delimiter rows for markdownlint MD060 ([33cf967](https://github.com/SteerSpec/strspc-sync/commit/33cf9674fc3a7d38b02de8b922675bf99a2d0c60))
