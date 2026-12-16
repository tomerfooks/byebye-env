module github.com/tomerfooks/byebye-env

go 1.26.0

require (
	filippo.io/age v1.4.0
	golang.org/x/term v0.49.0
)

require (
	filippo.io/hpke v0.4.0 // indirect
	golang.org/x/crypto v0.61.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
)

// v0.1.0 (a vault stored as a GitHub release asset) and v0.2.0 (a general tar+zstd
// packer) were earlier designs.
retract (
	v0.2.0
	v0.1.0
)
