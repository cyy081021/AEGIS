# Isolated WordPress 7.1.5 Docker Lab

Loopback-only (`127.0.0.1:18080`) WordPress 7.1.5 + MariaDB 11 target for AEGIS dynamic probing (`http-probe` and `authz-matrix`).

## Safety & Isolation Properties
- Bound exclusively to `127.0.0.1:18080` (MariaDB has no host port).
- `WP_HTTP_BLOCK_EXTERNAL` and `DISALLOW_FILE_MODS` are enabled in `wp-config.php`.
- Verifies the pinned `source-snapshot.zip` SHA-256 (`ec65ce08fb647c1531e6a8c54a6952b328401f6f6ae77f94882609564df08c31`) before unpacking into gitignored `.runtime/wordpress/`.
- Never modifies the original source archive.
- Generates local-only test accounts (`lab_admin`, `lab_editor`, `lab_subscriber`) plus fixture posts (`public`, `private`, `draft`) and writes session cookies + `X-WP-Nonce` headers to gitignored `.lab-identities.json`.

## Usage

Start Docker Desktop, then run:

```bash
python3 ops/wordpress-lab/setup-lab.py --zip "<path-to>/source-snapshot.zip"
```

Verify an already-running lab:

```bash
python3 ops/wordpress-lab/setup-lab.py --verify-only
```

Tear down containers, DB volume, and generated identity file:

```bash
python3 ops/wordpress-lab/setup-lab.py --down
```
