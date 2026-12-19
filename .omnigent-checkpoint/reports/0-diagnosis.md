# bd-9va5.16 round 1 diagnosis (implementer)
Tree: origin/main b93a61e1 + staged web/package.json, web/tests/data.test.mjs. All runs --workers=1 under lane-browser run, Playwright 1.63.0, load avg 41-65 on 12 cores.
- accessibility.spec.ts iphone+desktop+ipad: exit 0, 22 pass 0 fail 2 skip
- board-detail.spec.ts iphone: exit 0, 5 pass 0 fail 0 skip
- mermaid.spec.ts iphone: exit 0, 5 pass 0 fail 0 skip
- read.spec.ts iphone: exit 0, 43 pass 0 fail 0 skip
- keys.spec.ts desktop+ipad: exit 1, 91 pass 3 fail 0 skip (:50 desktop builtinKeys, ipad reservedKeys, ipad builtinKeys; test timeout, no soft assertion failed)
- Baseline keys.spec.ts desktop+ipad on git-archive of origin/main b93a61e1 (no change applied): exit 1, 91 pass 3 fail, same three tests
- CI Web E2E on main b93a61e1 (run 50432357661): fails [ipad] keys.spec.ts:50 builtinKeys 31.5s; 621 passed, 1 failed. Also fails at b2f38991 and ea643387.
Filed bd-lprx (deferred, discovered-from bd-9va5.16).
- accessibility skips: 2, both :88 context menu on iphone and ipad, declared test.skip(cls !== desktop && cls !== wide) at line 90; CI skips it the same way
