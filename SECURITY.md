# Security Policy

## Supported Versions

Security fixes are applied to the latest release and the current `main` branch. Older releases may not receive backported fixes.

## Reporting a Vulnerability

Please do not open a public issue for a suspected vulnerability. Report it privately through GitHub's private vulnerability reporting for this repository (Security tab > Report a vulnerability), if enabled. If that option is unavailable, contact the maintainer privately with the minimum details needed to reproduce the issue.

Please include the affected version or commit, the emulated service involved, and reproduction steps with any real credentials or data removed.

## Safe Use

Kumo is a local development and testing emulator. It does not authenticate requests, and by default it listens on `0.0.0.0`, so anyone who can reach the port can use the emulated services.

- Do not expose Kumo to untrusted networks or the public internet.
- Use dummy credentials only; never point Kumo at, or configure it with, real AWS credentials or production data.
- Bind to a loopback address when other machines do not need access, for example by setting `KUMO_HOST=127.0.0.1`, and use firewall rules when they do.
- Treat debug logs as sensitive: `KUMO_LOG_LEVEL=debug` can log full request bodies, which may include secrets or test data you would not want shared.
