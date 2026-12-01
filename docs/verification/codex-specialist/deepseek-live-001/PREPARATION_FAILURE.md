# Preparation failure: no run admitted

This directory preserves the first preparation attempt. It is not a model test.

The service and isolated database were created, but `git diff --binary HEAD`
under WSL remained in cross-filesystem I/O for more than five minutes while
building the pre-admission source stamp. The exact child process was checked
and terminated. The driver then recorded its preparation error and stopped the
service before disposing of the isolated database. No research run was admitted.

`provider-ledger-sql.json` is empty. `result.json` records zero confirmed or
uncertain provider sends, zero tool executions, and a clean credential scan.
The first application source was `c08a70f38ae39396857d89371a87277275848fd9`.

The next preparation uses the same application, model, materials, result
contract and generation budgets. `d94a281` changes only the driver's source
capture: an explicit native Git executable can be selected under WSL, its
Linux-only Git path overrides are removed, and each capture has a timeout.
It still records the actual HEAD and exact tracked-diff digest. A static import
test of that capture completed successfully without starting a model or tool.

The next directory, `deepseek-live-002`, is an independent attempt. Its name does
not mean that a previous real model generation occurred.
