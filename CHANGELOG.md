# Changelog

## [0.33.0](https://github.com/duy0611/dev-cli/compare/v0.32.0...v0.33.0) (2026-12-30)


### Features

* **cli:** add --workdir to start-agent, start-agent-team, shell and exec ([35236e9](https://github.com/duy0611/dev-cli/commit/35236e963a454268105de1e2bd29f447ed67387e))
* **cli:** make git work in worktrees inside a container's folders ([7d2c940](https://github.com/duy0611/dev-cli/commit/7d2c940acbdf9fc2e14e508e67da31befb87ea5e))
* **cli:** map a host directory to its path in a container ([722ef45](https://github.com/duy0611/dev-cli/commit/722ef45435dd76c21670a5e9f1f84aa1e1095856))
* **cli:** trust worktrees made after start and warn about them in guarded mode ([d195835](https://github.com/duy0611/dev-cli/commit/d195835750daf6321c3c5a45dde10af531a92860))
* **provider:** run exec in a given directory ([5e8fd21](https://github.com/duy0611/dev-cli/commit/5e8fd21510aeef74eb59ceec24d0fe5ed394d959))


### Bug Fixes

* **cli:** drop a worktree record git no longer tracks ([a97766d](https://github.com/duy0611/dev-cli/commit/a97766d7897168c97b303728bae43f79684ad3d1))
* **cli:** mount a repository's common directory once per container ([a6a3983](https://github.com/duy0611/dev-cli/commit/a6a3983ec6f0e03f614571f6ae7a48507a040993))
* **cli:** name core.hooksPath in the worktree-folder warning and trust folder children ([c2f7b29](https://github.com/duy0611/dev-cli/commit/c2f7b29bd3e9e422fa8cffdf6c868f0082bfe4f5))
* **cli:** warn on every guarded rebuild and gate common-dir trust on plain folders ([299f73d](https://github.com/duy0611/dev-cli/commit/299f73d2bed066f1f4f09f0608a5e5a9db950ef8))

## [0.32.0](https://github.com/duy0611/dev-cli/compare/v0.31.0...v0.32.0) (2026-12-19)


### Features

* **agent:** run goose and omp as agents ([50ffe42](https://github.com/duy0611/dev-cli/commit/50ffe42f2916baaf3fcc3f5856006ce7c84e231f))
* **dcgen:** add goose, omp and bun to the tool catalog ([14a2196](https://github.com/duy0611/dev-cli/commit/14a2196d26c8344db0a0584871baeaf95cd174c0))


### Bug Fixes

* **agent:** keep goose server args and read a null config.yaml as empty ([05976db](https://github.com/duy0611/dev-cli/commit/05976dbe388da015515307a7ee12fddcf3b9c3c1))
* **dcgen:** install goose from its latest stable release ([fc4c834](https://github.com/duy0611/dev-cli/commit/fc4c834b6d8a2667b96428dc883416ee33ab8dc6))

## [0.31.0](https://github.com/duy0611/dev-cli/compare/v0.30.0...v0.31.0) (2026-12-19)


### Features

* **cli:** let --kube-context copy several contexts ([8ec59c2](https://github.com/duy0611/dev-cli/commit/8ec59c278bc10252f8711f62aef9dbd84d46471c))
* **kubetoken:** merge copied contexts into one kubeconfig ([320a2e7](https://github.com/duy0611/dev-cli/commit/320a2e7204fe77347b962fd45f132b8a8f941595))

## [0.30.0](https://github.com/duy0611/dev-cli/compare/v0.29.0...v0.30.0) (2026-12-14)


### Features

* **cli:** add container kube-clear ([41c68a5](https://github.com/duy0611/dev-cli/commit/41c68a5c9fbcf83c3841ffa7e8bb55c527245c3c))
* **cli:** copy one kube context into a container with --kube-context ([461789b](https://github.com/duy0611/dev-cli/commit/461789b0a3440aa78d312dba9af1d4a532371dc2))
* **kubetoken:** copy one context from the host kubeconfig ([1ab3326](https://github.com/duy0611/dev-cli/commit/1ab332619eb31419bc98b925748e7d10520c5f0f))


### Bug Fixes

* **cli:** refuse --kube-context NAME and read the context before Up ([77b5777](https://github.com/duy0611/dev-cli/commit/77b5777324d80221c43e5de77312a2b74be9c62c))

## [0.29.0](https://github.com/duy0611/dev-cli/compare/v0.28.0...v0.29.0) (2026-12-02)


### Features

* **cli:** complete workspace, container and worktree names ([6b048d4](https://github.com/duy0611/dev-cli/commit/6b048d4051e557d454dc7e2803492ad4a4d20757))
* **cli:** complete workspace, container and worktree names ([4268740](https://github.com/duy0611/dev-cli/commit/42687401f7c11ed6c3b1eda3bc0b04068daac79d))


### Bug Fixes

* **cli:** complete audit across workspaces and only prompt agents ([f95b922](https://github.com/duy0611/dev-cli/commit/f95b9222489fa52d0f17491d7b2a6f26bdeae3f8))
* **herdr:** record the workspace id so worktree remove closes it ([11b02a8](https://github.com/duy0611/dev-cli/commit/11b02a85ae20038648ea213d91ff40b0b38c6c0a))
* **store:** escape the database path and shorten the completion lock wait ([2dd84b0](https://github.com/duy0611/dev-cli/commit/2dd84b0366a6381aee57b6e1c8332595f80cd37a))

## [0.28.0](https://github.com/duy0611/dev-cli/compare/v0.27.0...v0.28.0) (2026-11-30)


### Features

* **cli:** default worktree branch and path, find the worktree in container create ([1b7209e](https://github.com/duy0611/dev-cli/commit/1b7209e3ffabce1516f41a2edb5849c7ca2e6ee7))

## [0.27.0](https://github.com/duy0611/dev-cli/compare/v0.26.0...v0.27.0) (2026-11-28)


### Features

* **cli:** add short aliases for top-level commands ([004f4c7](https://github.com/duy0611/dev-cli/commit/004f4c7a08ce222b1eb4542bf9c9997b681894e9))
* **cli:** add workspace ssh-agent on|off ([6eda345](https://github.com/duy0611/dev-cli/commit/6eda345cf4576181983520d22323651641a76d29))

## [0.26.0](https://github.com/duy0611/dev-cli/compare/v0.25.0...v0.26.0) (2026-11-25)


### Features

* **cli:** add --config to container create ([76bff4d](https://github.com/duy0611/dev-cli/commit/76bff4dbd13349029372f98977fb34a9cf5f5516))

## [0.25.0](https://github.com/duy0611/dev-cli/compare/v0.24.0...v0.25.0) (2026-11-23)


### Features

* **devcontainer:** add Claude statusline to the dev container ([14cad29](https://github.com/duy0611/dev-cli/commit/14cad2929c10987e4189720f8b50d762be095f19))

## [0.24.0](https://github.com/duy0611/dev-cli/compare/v0.23.0...v0.24.0) (2026-11-22)


### Features

* **secret:** add keyring backend for the freedesktop Secret Service ([8eceb7f](https://github.com/duy0611/dev-cli/commit/8eceb7ff5d8e07ca12670ab8a72b4dd894c1171e))
* **secret:** match multiple keyring attributes ([0d694b8](https://github.com/duy0611/dev-cli/commit/0d694b820906714d2eaf080ebc9b607de41c42d2))

## [0.23.0](https://github.com/duy0611/dev-cli/compare/v0.22.3...v0.23.0) (2026-11-20)


### Features

* **cli:** pick team models by tier and save tiers per tool ([f3acb66](https://github.com/duy0611/dev-cli/commit/f3acb669410acefe90c1ba50a9d80c7ea709dd2b))
* **store:** save team model tiers per tool ([61f646f](https://github.com/duy0611/dev-cli/commit/61f646f5a27102af2af254e7762b8227d5159ca4))
* **team:** add architect and tester roles behind a single-editor gate ([2ab5348](https://github.com/duy0611/dev-cli/commit/2ab5348e123ed445081d48d2a2c66f41e4f884ff))
* **team:** give each worker a role persona and report format ([94e8fc7](https://github.com/duy0611/dev-cli/commit/94e8fc7c24e0bcd1ddf32c9309e44c36d0dca02b))
* **team:** make the lead a chief of staff that escalates ([ae59c2a](https://github.com/duy0611/dev-cli/commit/ae59c2a843c22fb64fbc22215f53623424556fb6))
* **team:** resolve worker models from tiers ([6227415](https://github.com/duy0611/dev-cli/commit/62274155cfa2b10e4ea8abb353fed61be69cdfb5))
* **team:** title each task and show what a retry belongs to ([e04bdad](https://github.com/duy0611/dev-cli/commit/e04bdad97415b0b7ac35f13b326c06c034649726))


### Bug Fixes

* **team:** build a resumed lead's instruction from its run and tighten the rules ([c6ce16a](https://github.com/duy0611/dev-cli/commit/c6ce16ab828e30d1dd74116c8b0e839d8f169dcb))

## [0.22.3](https://github.com/duy0611/dev-cli/compare/v0.22.2...v0.22.3) (2026-11-16)


### Bug Fixes

* **dcgen:** install claude-code through npm on the node feature ([4aff4d9](https://github.com/duy0611/dev-cli/commit/4aff4d97189c2008072848cb16d7773f517415af))

## [0.22.2](https://github.com/duy0611/dev-cli/compare/v0.22.1...v0.22.2) (2026-11-15)


### Bug Fixes

* **dcgen:** install npm-packages after the node feature ([6c57ee2](https://github.com/duy0611/dev-cli/commit/6c57ee25d91c537f41fd3a4c1e4ddba457a8ff24))
* **provider:** keep setting values off the host's process list ([05b929d](https://github.com/duy0611/dev-cli/commit/05b929d003213165b3b442b783ebe7b6cc29acbc))

## [0.22.1](https://github.com/duy0611/dev-cli/compare/v0.22.0...v0.22.1) (2026-11-15)


### Bug Fixes

* **ci:** smoke-test the buzz binary with --help, which it supports ([fbd1215](https://github.com/duy0611/dev-cli/commit/fbd1215a2f7ab79076ee55afc40ba203f46551cb))

## [0.22.0](https://github.com/duy0611/dev-cli/compare/v0.21.0...v0.22.0) (2026-11-15)


### Features

* **acp:** serve a container's agent to ACP clients ([1435bfe](https://github.com/duy0611/dev-cli/commit/1435bfe1f718c67e7f548de7289c12df72f34c9a))
* agent acp buzz integration ([c95b29a](https://github.com/duy0611/dev-cli/commit/c95b29a74e803f9aac77ceb7479ead7aed5d7855))

## [0.21.0](https://github.com/duy0611/dev-cli/compare/v0.20.0...v0.21.0) (2026-11-04)


### Features

* **cli:** add --copy image,state to container create --from ([7dfd353](https://github.com/duy0611/dev-cli/commit/7dfd3530ffefbb53eae55f6f46f3a4834a28a39d))
* **cli:** dev container remove --keep-state keeps the state volume ([0274755](https://github.com/duy0611/dev-cli/commit/02747557680d653de16cd5cb00a0e0c8fa7001de))
* **guard:** compare only the entries that decide a container's image ([185b0fb](https://github.com/duy0611/dev-cli/commit/185b0fb5474150ba557f863b3401c5322693e5e5))
* **local:** snapshot a source image and copy its state volume ([72a2e1e](https://github.com/duy0611/dev-cli/commit/72a2e1e90c4024077a21aa1367e792ca81bd5f4a))


### Bug Fixes

* **cli:** check a copied image's Features and refuse an existing name first ([6cdd2c7](https://github.com/duy0611/dev-cli/commit/6cdd2c7172ac7a41de94446d839207b260100cbd))
* **cli:** leave a kept state volume to --copy image and explain it to --copy state ([db4dba0](https://github.com/duy0611/dev-cli/commit/db4dba08bf2bd48789782f7962a34a09bb1a6aba))
* **cli:** pass RemoveOpts to Remove in --copy rollback ([bb53654](https://github.com/duy0611/dev-cli/commit/bb53654b931affcdb8a48bf4e14908374d37404b))
* **cli:** roll back a --copy create fully and check generated sources' images ([0d3e57c](https://github.com/duy0611/dev-cli/commit/0d3e57c82362227615e0b2bd757806ba9ab56d2e))
* **local:** keep the base image's settings in a copied image and use it once ([e129204](https://github.com/duy0611/dev-cli/commit/e129204a98cb1506a1c36ddba5fc0ca41e0388a8))
* **local:** snapshot a copied image without the source's own config ([0a636bc](https://github.com/duy0611/dev-cli/commit/0a636bcc51e5bbbab00d946de1625ddd57d420ec))
* **local:** tag an unbuilt source's image as-is and settle the snapshot after any first start ([af46e04](https://github.com/duy0611/dev-cli/commit/af46e0472d308724f2c72db5bb5d017c32b8fa8e))

## [0.20.0](https://github.com/duy0611/dev-cli/compare/v0.19.0...v0.20.0) (2026-10-27)


### Features

* **agentcfg:** seed opencode.json from agents.yaml ([27155dd](https://github.com/duy0611/dev-cli/commit/27155dd6866df68c00876d0c6df153a238545627))
* **team:** add start-agent-team with dev-team dispatch, team list and team logs ([ff9ba63](https://github.com/duy0611/dev-cli/commit/ff9ba63321829e4f7d6318a3b5359bb381ddbde0))


### Bug Fixes

* **relay:** make the agent-readiness test independent of accept-queue limits ([70329db](https://github.com/duy0611/dev-cli/commit/70329db9cf9b7e9dd9a6dd5c2f8cd6c5ca839d80))
* **relay:** wait for the test agent to listen, not for its socket file ([9c5b460](https://github.com/duy0611/dev-cli/commit/9c5b46096d16577877c1979e9861dd3d205cc443))

## [0.19.0](https://github.com/duy0611/dev-cli/compare/v0.18.0...v0.19.0) (2026-10-25)


### Features

* **cli:** print the container record in config show ([599c330](https://github.com/duy0611/dev-cli/commit/599c330a6a21463d54cc0aebe702bc2f747d84c8))

## [0.18.0](https://github.com/duy0611/dev-cli/compare/v0.17.0...v0.18.0) (2026-10-20)


### Features

* **cli:** an unprotected mode, the folder live with .git writable ([dea2525](https://github.com/duy0611/dev-cli/commit/dea252517c240516fc076aabf5829737b0a7372e))
* **cli:** rebuild --mode changes a container's mode ([b037303](https://github.com/duy0611/dev-cli/commit/b0373036327d13d507ee1fa069dbcfdaa67421d5))
* **provider:** a rebuild that seeds a fresh isolated workspace ([059ee5d](https://github.com/duy0611/dev-cli/commit/059ee5d34921fc0b532fa377dbd84ea4aeca8331))
* **store:** record a container's change of mode ([dfc06d2](https://github.com/duy0611/dev-cli/commit/dfc06d2a1eeebb0f44cfd47e05bbb6c042d0bbcf))


### Bug Fixes

* **cli:** a mode change is not configuration drift ([339b617](https://github.com/duy0611/dev-cli/commit/339b61741ee43da4a4c2b1dca6f27b6ef0b0a58b))

## [0.17.0](https://github.com/duy0611/dev-cli/compare/v0.16.0...v0.17.0) (2026-10-19)


### Features

* **agent:** start claude, opencode and hermes with a first message ([803af6e](https://github.com/duy0611/dev-cli/commit/803af6e7a4e2862db44f5ee18428a5d08c8fcfd6))
* **cli:** dev diff edit and complete ([2ec25cc](https://github.com/duy0611/dev-cli/commit/2ec25cc9d0e4601633a8a64a61580aa728437b3e))
* **review:** read a guarded container's diff and carry review comments ([d379e9d](https://github.com/duy0611/dev-cli/commit/d379e9d5cb8878a73c62619f06092819eb733e55))
* **store:** keep a container's diff review draft and sent round ([701890a](https://github.com/duy0611/dev-cli/commit/701890ad8847ef2a9aed290ac019c2eecd9c953f))


### Bug Fixes

* mark diff command as experimental ([713de02](https://github.com/duy0611/dev-cli/commit/713de02cf21e28b7a391a6583af1a4804e6327c4))

## [0.16.0](https://github.com/duy0611/dev-cli/compare/v0.15.0...v0.16.0) (2026-10-18)


### Features

* **build:** speed up container creation ([7482fcf](https://github.com/duy0611/dev-cli/commit/7482fcf7155770547c13d7cab008dd4e7cc3145c))
* **cli:** local containers built for the engine's architecture ([f287319](https://github.com/duy0611/dev-cli/commit/f287319d10b9d3007198b117df9207e9580f8fb9))

## [0.15.0](https://github.com/duy0611/dev-cli/compare/v0.14.0...v0.15.0) (2026-10-18)


### Features

* **build:** switch from devcontainer features to mise for go and go tools ([8612609](https://github.com/duy0611/dev-cli/commit/8612609cd9b983c373048bbb1e4c7b97ad53dafc))
* **cli:** create a container on several folders ([895b08b](https://github.com/duy0611/dev-cli/commit/895b08b0021b2793d7e6d11b326db200397cc42b))
* **cli:** name the Herdr agent with start-agent --agent-name ([f53d110](https://github.com/duy0611/dev-cli/commit/f53d1107f8aed8bdad37241844e42f5be4769e73))


### Performance

* **dcgen:** skip the go feature's tool builds ([6781068](https://github.com/duy0611/dev-cli/commit/6781068ffb6bd65f20e0c57c2832c1636d8cee1b))

## [0.14.0](https://github.com/duy0611/dev-cli/compare/v0.13.0...v0.14.0) (2026-10-13)


### Features

* **cli:** trust github.com's host key in every started container ([e1b488e](https://github.com/duy0611/dev-cli/commit/e1b488ea3296b293297f50f3227cc39d53993130))
* **cli:** verify github.com's scanned host keys against its fingerprints ([0eb5ceb](https://github.com/duy0611/dev-cli/commit/0eb5ceb721abe25e13dfe831b9379ef2ee34c038))


### Bug Fixes

* **cli:** keep isolated work until it is merged or pushed ([cbc4d63](https://github.com/duy0611/dev-cli/commit/cbc4d63ff269234a5e2d0fe5b7556711e961a548))
* **env:** pass the git identity as GIT_AUTHOR_* and GIT_COMMITTER_* ([fe92c35](https://github.com/duy0611/dev-cli/commit/fe92c35e2abda64e0e31289db04ba6e0b5bcf761))

## [0.13.0](https://github.com/duy0611/dev-cli/compare/v0.12.0...v0.13.0) (2026-10-12)


### ⚠ BREAKING CHANGES

* **cli:** worktree create no longer takes the container flags (--generate, --tools, --from, --no-start, --no-persist-state, --agent-config, --no-agent-config, --allow-privileged); run dev container create in the checkout instead.

### Features

* **cli:** default container create's folder to the current directory ([83022c9](https://github.com/duy0611/dev-cli/commit/83022c9f5da4eba73e912c69a38c67aa189045f2))
* **cli:** guarded mode mounts .git read-only as one directory ([e2704c7](https://github.com/duy0611/dev-cli/commit/e2704c7d5cf28a7ea46d6aa1da573ae92968c38e))
* **cli:** isolated mode copies the folder into a volume the container owns ([470b418](https://github.com/duy0611/dev-cli/commit/470b418cdf3093aa6f780e40ce68bab418506561))
* **cli:** show each container's mode, and warn about legacy ones ([6f6bb7f](https://github.com/duy0611/dev-cli/commit/6f6bb7f5fd8ec80981e0e13ef1ed43d5e04bded5))
* **cli:** workspace init --from copies a workspace's settings ([9c0d402](https://github.com/duy0611/dev-cli/commit/9c0d402027ab8f496706b2d8783e2d3ca556fe34))
* **cli:** worktree create makes the checkout only ([c96e3b3](https://github.com/duy0611/dev-cli/commit/c96e3b3a13ef30f1f1f980b7c0d2d3602a9e5a66))
* **herdr:** name the agent after its container ([0f11957](https://github.com/duy0611/dev-cli/commit/0f119570bf2224efea648bd09f73b415489da3f5))
* **k8s:** default PVC size to 1Gi ([40956ba](https://github.com/duy0611/dev-cli/commit/40956ba6853a35dc95221417ff1e08324132242a))
* **store:** record a container's mode and worktree repository ([89f3353](https://github.com/duy0611/dev-cli/commit/89f335399f7b0070bf43c300dd22a3f983d15e4a))


### Bug Fixes

* **cli:** trust the mounted repository inside the container ([022f899](https://github.com/duy0611/dev-cli/commit/022f8999b8baf79312c96bf123a28a96e641fe80))
* **local:** seed an isolated container as the remote user, with no git guard ([73cbfcd](https://github.com/duy0611/dev-cli/commit/73cbfcd2d610428497065cc25a03f9352f3b74eb))

## [0.12.0](https://github.com/duy0611/dev-cli/compare/v0.11.0...v0.12.0) (2026-10-10)


### Features

* **cli:** record relay drops in the audit log ([33ac6a1](https://github.com/duy0611/dev-cli/commit/33ac6a1ed55c73f06ee97adbdf0510dd39be81da))
* **relay:** restart a dropped relay on the same socket ([f766080](https://github.com/duy0611/dev-cli/commit/f766080fdef78b20e8c017bf897dffbf3c416772))


### Bug Fixes

* **relay:** bound a hung respawn by the budget, and record no drop for an interrupted session ([71a954d](https://github.com/duy0611/dev-cli/commit/71a954d13361c339cb0abb2282d0b5012d09ed2e))
* **relay:** remove only the socket the relay created, and stand down once replaced ([8cf8d1a](https://github.com/duy0611/dev-cli/commit/8cf8d1a114da84382d888e0dd8dd470d3f00cbcb))

## [0.11.0](https://github.com/duy0611/dev-cli/compare/v0.10.0...v0.11.0) (2026-10-10)


### Features

* **cli:** hold read-only what host git runs from the working tree ([721cec1](https://github.com/duy0611/dev-cli/commit/721cec15d2665dc2b89ea9ea23908ed352c67b72))

## [0.10.0](https://github.com/duy0611/dev-cli/compare/v0.9.0...v0.10.0) (2026-10-09)


### Features

* **cli:** keep host git from running what a container writes under .git ([5943ae5](https://github.com/duy0611/dev-cli/commit/5943ae579c33c113527505859109c089c77346cf))
* **cli:** record what dev does to containers in an audit log, read with dev audit ([bbcd5e1](https://github.com/duy0611/dev-cli/commit/bbcd5e14d7b1d43ad9ed0a283f06717f7faa7ad8))
* **cli:** refuse a configuration that asks its engine for the host unless --allow-privileged ([8eeb6f2](https://github.com/duy0611/dev-cli/commit/8eeb6f2a46b6f8c522b67fd9e23a032e0ca08aa8))
* **cli:** refuse a rebuild whose project configuration changed unless --accept-config ([b19c307](https://github.com/duy0611/dev-cli/commit/b19c307caf10c4257b59eff65f494870a71e4bdf))
* **k8s:** apply the default seccomp profile to the pod ([78cb2b3](https://github.com/duy0611/dev-cli/commit/78cb2b3b22c7a6d63facb5802297b0acc07b27a8))

## [0.9.0](https://github.com/duy0611/dev-cli/compare/v0.8.0...v0.9.0) (2026-10-08)


### Features

* **cli:** container create --from ([7ae4796](https://github.com/duy0611/dev-cli/commit/7ae4796ea7e45617925961b0a24085b1e5c6f104))
* **cli:** show config origin in container list ([4123fd2](https://github.com/duy0611/dev-cli/commit/4123fd205c7e2574d5e33b51a78ad2aef87b84b7))
* **cli:** worktree create --from ([02327bf](https://github.com/duy0611/dev-cli/commit/02327bf33bbbf615ffc696edd4dcc1d620776f6f))

## [0.8.0](https://github.com/duy0611/dev-cli/compare/v0.7.0...v0.8.0) (2026-10-05)


### Features

* **cli:** copy listed ignored files into a new worktree ([4b087f6](https://github.com/duy0611/dev-cli/commit/4b087f6dbc5635a743742dd1494e4b6317e1667e))
* **cli:** time out container list status lookups ([a3c1a44](https://github.com/duy0611/dev-cli/commit/a3c1a44206d0cd9e121fffe112bf29d26480fe3c))
* **gitwt:** list ignored, matching and tracked files ([7065e61](https://github.com/duy0611/dev-cli/commit/7065e61014ba364b4abb71e6f8971ad148808770))
* **wtseed:** select and copy ignored files into a new checkout ([f4d07a0](https://github.com/duy0611/dev-cli/commit/f4d07a0da046a2612d5038e9dc6198a6a9e34620))

## [0.7.0](https://github.com/duy0611/dev-cli/compare/v0.6.0...v0.7.0) (2026-09-29)


### Features

* override the workspace's ssh agent forwarding per command ([6f3e5b8](https://github.com/duy0611/dev-cli/commit/6f3e5b836b5a2a341bf1349deca93ef83a5ac2c0))
* override the workspace's ssh agent forwarding per command ([0eb6f70](https://github.com/duy0611/dev-cli/commit/0eb6f70b08d797ed2daf0a0e61416bf871041fa8))
