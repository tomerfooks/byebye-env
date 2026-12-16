module github.com/tomerfooks/byebye-env

go 1.26.0

require (
	filippo.io/age v1.4.0
	github.com/klauspost/compress v1.21.0
	golang.org/x/term v0.49.0
)

require (
	filippo.io/hpke v0.4.0 // indirect
	golang.org/x/crypto v0.61.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
)

// v0.1.0 was an earlier design (a vault stored as a GitHub release asset) with a different file format.
retract v0.1.0
