# Security policy

Please report vulnerabilities privately through [GitHub's advisory form](https://github.com/tomerfooks/byebye-env/security/advisories/new), not in a public issue. You should get a reply within a week.

Useful reports include anything that lets someone:

- make `unpack` overwrite a differing file without `-force`, or `push` commit plaintext;
- run code or exhaust memory through a crafted `.age` or `.env` file;
- make byebye-env leak the passphrase or decrypted values (to disk, logs, the network or another process) beyond what the README describes;
- supply the passphrase without a terminal.

Flaws in the age format or its Go implementation belong upstream at [FiloSottile/age](https://github.com/FiloSottile/age); tell us too, so we can update.

The threat model is in the README under "Security model". A compromised machine, and secrets after they have been exported into a shell, are out of scope.

Only the latest release gets fixes.
