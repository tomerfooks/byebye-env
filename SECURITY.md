# Security policy

Please report vulnerabilities privately through [GitHub's advisory form](https://github.com/tomerfooks/byebye-env/security/advisories/new), not in a public issue. You should get a reply within a week.

Useful reports include anything that lets someone:

- decrypt a vault, or test password and PIN guesses faster than one Argon2id run each;
- make byebye-env accept a modified, forged or rolled-back vault;
- make byebye-env leak the password, PIN or decrypted values (to disk, logs, the network or another process) beyond what the README describes;
- run code through a crafted vault, `.env` file or GitHub response.

The threat model is in the README under "Security model". A compromised machine, and secrets after they have been exported into a shell, are out of scope.

Only the latest release gets fixes.
