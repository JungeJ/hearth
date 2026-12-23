# Security

## Reporting a vulnerability

Please report security problems **privately**, with **Report a vulnerability** on the repository's
**Security** tab. Do not open a public issue for them.

Describe what you found, how to reproduce it, the version or commit, and what an attacker could do with it.
This is a small hobby project: expect an answer when time allows, not within a fixed term.

Only the latest version of `main` gets security fixes.

## Running it safely

Hearth stores precise locations of people, so take care of the server it runs on:

- Always use HTTPS, and a long random `JWT_SECRET`.
- Keep `.env` private (`chmod 600 .env`) and never commit it.
- Leave `REGISTRATION=invite` on, unless you want anyone who finds the server to be able to sign up.
- Protect the backups: they contain everybody's data, and `config-*.tgz` contains the secrets.
- Update now and then, also to get fixes in the base images (`docker compose build --pull`).
