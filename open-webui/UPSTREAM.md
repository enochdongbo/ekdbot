# Open WebUI upstream

This directory is a vendored snapshot of the official
[Open WebUI repository](https://github.com/open-webui/open-webui), release
`v0.9.1`, pinned to commit
`0a8a620fb6fd4c914494f56ac06475bd5f95a985`.

The complete tracked upstream tree was imported without its `.git` directory.
The import contains 4,958 files (about 110 MiB). `LICENSE`, `LICENSE_NOTICE`,
and `LICENSE_HISTORY` are retained byte-for-byte from the pinned source.

## License and branding

Use and distribution are governed by the upstream license files in this
directory, including the license history for material under earlier terms.
The current Open WebUI license permits altered branding only when end-user
access does not exceed 50 individual people in any rolling 30-day period,
unless specific written or enterprise permission allows more. EKDBot must
retain Open WebUI branding if it exceeds that limit without such permission.
Self-signup must remain disabled for the owner-only deployment.

## Updating the snapshot

Keep EKDBot-specific adapters and deployment changes outside this directory
where practical. To update, fetch an official release into a clean temporary
checkout, verify that its tag resolves to the intended commit, and compare its
tracked tree with this snapshot before applying the reviewed changes. Preserve
all upstream license files and record the new tag and commit here. Do not copy
`.git`, local environment files, runtime data, caches, virtual environments, or
installed dependencies into this snapshot.
