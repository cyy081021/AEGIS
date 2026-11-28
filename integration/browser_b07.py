"""Run B07 configuration and signed resource views against the local service."""
import argparse
from pathlib import Path
from tempfile import TemporaryDirectory

from component_trust_b07 import core_fixture, skills_fixture
from http_fixture import must
from workbench_browser_v06 import exercise


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", required=True, type=Path)
    parser.add_argument("--windows-browser", action="store_true")
    args = parser.parse_args()
    with TemporaryDirectory(prefix="aegis-b07-signers-") as folder:
        def seed(api, data):
            project = "/" + data["project"]
            config = must(api, "owner", "GET", project + "/agent-configs/document-review")["config"]
            manifest = core_fixture(api, project, config, exercise=False)[0]
            skills_fixture(api, project, data["material"], Path(folder))
            data["b07_manifest"] = manifest["id"]

        exercise(args.out, args.windows_browser, after_seed=seed, extra_script="e2e/components-b07.mjs",
                 service_env={"AEGIS_SKILL_TRUST_ADMINS": "owner", "AEGIS_CLOUD_PROVIDER_FILE": ""})


if __name__ == "__main__":
    main()
