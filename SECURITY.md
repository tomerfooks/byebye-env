# Security policy

Please report vulnerabilities privately through [GitHub's advisory form](https://github.com/tomerfooks/byebye-env/security/advisories/new), not in a public issue. You should get a reply within a week.

Useful reports include anything that lets someone:

- see the passphrase or decrypted data through a command line, environment variable, log or file beyond what the README describes;
- make byebye-env overwrite a differing file without a yes, or commit anything other than the encrypted file;
- run code through a crafted file name or encrypted file.

The README's "Security" section describes what the format does not protect against, including the lack of authentication in `openssl enc`. A compromised machine and a decrypted plaintext file are out of scope.

Only the latest release gets fixes.
