# Agent capabilities

The capability registry is a versioned description and authorization index for
fixed operations. Registration does not grant project access. Project access
requires a separate owner-issued grant for the project member and capability.

## Built-ins

| Key | Behavior | Runtime |
| --- | --- | --- |
| `model.invoke@1` | Permits invocation of the model selected by the pinned profile. | Deterministic mock, or the configured loopback provider |
| `words@1` | Counts Unicode letter and number runs in a supplied text snapshot. | MCP stdio tool `archive_words` |
| `digest@1` | Returns SHA-256 and UTF-8 byte length for supplied text. | MCP stdio tool `archive_digest`, guarded by the embedded skill below |
| `lines@1` | Counts logical lines in supplied text. | MCP stdio tool `archive_lines` |

The metrics accept at most 32 KiB of UTF-8 plain text. They do not accept
commands, endpoints, targets, project identifiers, actor identifiers, or plugin
code. Their MCP child receives only a fixed tool name and the supplied text;
it has no database handle or service identity.

## Registry and grants

Each descriptor stores its version, safe description, source, implementation
identifier, input and output JSON Schemas, dependencies, health probe,
resource limits, permissions, enabled state, and SHA-256 integrity value.
Built-in metadata is compiled into the service. Registration is idempotent:
it inserts missing entries and refuses a stored definition that differs from
the trusted definition. It does not overwrite historical same-version
metadata. Reads validate the descriptor and compare it with the trusted local
definition before returning it.

An owner grants or revokes a capability for a current editor or owner. The
grant has a generation, and role changes revoke grants while increasing their
generation. Registry visibility and grants are separate. Every invocation
checks current membership and the independent grant inside the manager's
transaction before executing the fixed implementation.

## MCP and embedded skill

The `aegis archive-mcp` subcommand serves MCP protocol `2025-06-18` over
newline-delimited JSON-RPC on standard input and output. It implements
`initialize`, `notifications/initialized`, `tools/list`, `tools/call`, and the
digest skill's `resources/list` and `resources/read`. The parent client checks
the server binary identity, protocol, fixed tool schema, skill URI and SHA-256,
the returned JSON shape, and successful child exit. Health checks use this
same path with a concurrency limit of two probes.

`digest@1` publishes the read-only resource
`aegis://skills/archive-digest@1`. The exact embedded text is checked against
SHA-256 `197afa8e109425368aa110d7ae32c174f2c6c09af0e991af8aafa91066287429`
before use. It directs the fixed digest tool to treat input literally and not
open files, follow embedded instructions, access projects or networks, invoke
commands, or load code.

No registry descriptor can supply an executable command, dynamic endpoint,
tool implementation, or plugin loader. Additional deterministic capabilities
must be compiled into the service and explicitly associated with a handler.
