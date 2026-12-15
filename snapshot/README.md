`make build REPO=owner/name` downloads the published vault into this folder as
`vault.bin`, and the binary embeds it. The embedded copy is the offline
snapshot (`-offline`) and the floor for the rollback check. `vault.bin` is in
`.gitignore`: the binaries in this repo's releases are built without one.
