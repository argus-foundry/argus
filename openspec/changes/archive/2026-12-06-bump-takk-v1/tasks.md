## 1. Upgrade

- [x] 1.1 Bump the pin with `make takk-bump VERSION=v1.2.2`
- [x] 1.2 Open a store seeded by v0.11.0 with the new build and read its board and item

## 2. Host behavior (tests first)

- [x] 2.1 Accept a blocking Action with a trigger, not pending
- [x] 2.2 Guard that Argus boards cannot be archived and the proxy exposes no archive routes
- [x] 2.3 Name Settings > Item types in the task-kind conflict message

## 3. Finish

- [x] 3.1 Update board gotchas and the knowledge index
- [x] 3.2 Archive this change and run `make pre-pr`
