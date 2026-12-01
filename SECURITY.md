# Security Policy

## Scope

Cuimhne handles sensitive local Signal Desktop message databases, OS keychain/safeStorage key unwrapping, and exported chat archives.

- All processing is strictly local and offline-first; no chat data or keys may leave the machine.
- Signal Desktop decryption keys are unwrapped in memory only and must never be written to logs, exports, error messages, or commits.
- Untrusted message content and attachment filenames are treated strictly as data, never executable instructions or HTML.

## Reporting a Vulnerability

Please report security issues privately to the repository owner (Christopher Rueber) via the development forge's private security advisory or direct contact rather than opening a public issue.

- **Response window:** Initial acknowledgment within 72 hours.
- **Supported versions:** Latest release on `main`.
