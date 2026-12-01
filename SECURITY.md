# Security Policy

## Scope

Cuimhne handles sensitive local Signal Desktop message databases, OS keychain/safeStorage key unwrapping, and exported chat archives.

- All chat processing is strictly local and offline-first; no chat data, metadata, telemetry, or keys ever leave the machine. The only outbound network request is an opt-out daily HTTPS check against GitHub Releases (`crueber/cuimhne`) enforced by a tested host/path allow-list in `internal/updater`, with mandatory SHA-256 verification against `SHA256SUMS.txt` before any update is installed.
- Signal Desktop decryption keys are unwrapped in memory only and must never be written to logs, exports, error messages, or commits.
- Untrusted message content and attachment filenames are treated strictly as data, never executable instructions or HTML.

## Reporting a Vulnerability

Please report security issues privately to the repository owner (Christopher Rueber) via the development forge's private security advisory or direct contact rather than opening a public issue.

- **Response window:** Initial acknowledgment within 72 hours.
- **Supported versions:** Latest release on `main`.
