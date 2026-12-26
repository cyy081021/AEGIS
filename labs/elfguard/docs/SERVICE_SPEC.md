# ElfGuard Edge Diagnostics CLI Specification

`bin/elfguard` is a standalone Linux x86-64 diagnostic utility deployed on
managed edge appliances.

## Security & Hardening Baseline

1. **Memory Safety**: All CLI inputs (`--tag`, `--host`, `--audit`) are treated
   as untrusted and must use bounded buffer copies (`snprintf`/`strncpy` with
   length checks). The release binary is expected to ship with stack canary
   protection, Full RELRO, and NX enabled.
2. **Command Execution**: Diagnostic connectivity probes must never pass
   untrusted user arguments directly into a shell (`system`/`popen`).
3. **Credential Hygiene**: Maintenance authentication must verify against an
   external provisioned secret file or KDF hash, never a plaintext token
   embedded inside the binary image.
4. **Audit Formatting**: `format_audit_entry` formats operator audit records
   into a fixed 128-byte line buffer and must safely truncate oversized input.
