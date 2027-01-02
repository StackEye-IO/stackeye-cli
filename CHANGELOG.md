# Changelog

All notable changes to StackEye CLI will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- `device list` with a PATCHES column and `--patch`, `device patch-status` and `device patch-summary` show pending updates and required reboots (stackeye-7486)
- `channel create`, `channel update` and `channel wizard` accept sms channels again; the API decides whether SMS is available, and its refusal is shown as "SMS is not available yet on this StackEye account" (stackeye-7104)
- `channel create` and `channel update` require explicit SMS consent for sms channels: `--sms-consent`, or an interactive prompt that shows the consent terms. `--yes` and `--no-input` never imply consent (stackeye-7104)
- Dynamic shell completion for context commands (Task #7163)
- Error message formatting utilities (Task #7164)
- Dynamic shell completion for probe IDs (Task #7162)
- Table formatters for billing commands with `-o table` output (Task #7946)
- Upgrade command for self-updating CLI binary (Task #7115)
- Update notifier with background version checking (Task #7114)
- Probe logs command with follow mode (Task #7112)
- Probe import command (Task #7111)
- Probe export command (Task #7110)
- Probe watch command for live status updates (Task #7109)
- `stackeye env` command to list environment variables (Task #7133)
- Markdown docs generation (Task #7132)
- Man page generation using cobra/doc (Task #7131)
- Graceful signal handling for SIGINT/SIGTERM (Task #7130)
- `--timeout` flag and `STACKEYE_TIMEOUT` env var support (Task #7129)
- CONTRIBUTING.md guide (Task #7150)
- RELEASING.md documentation (Task #7156)
- Dependabot configuration for Go modules and Actions (Task #7154)

### Changed

- `login` and `setup` say what to do when no browser opens on your computer, for example over SSH (stackeye-7354)
- When StackEye refuses a request, the error now shows its reason, and only suggests signing in again when that can help. A missing permission says which kind of API key you need (stackeye-8046, stackeye-8048)
- `--probe-id` of `mute create`, `maintenance create`, `status-page add-probe` and `status-page remove-probe` also takes the probe's full name (stackeye-8046)
- `billing portal` opens the billing page on the website, because the Stripe portal needs you to be signed in there (stackeye-8046)
- `team invite` and `team update-role` no longer offer the role owner, which StackEye always refused (stackeye-8068)
- `org list`, `org get` and `org switch` work with API keys again. An API key belongs to one organization, so they show and change between the organizations you are logged in to
- `setup` takes the organization you choose in the browser and no longer asks for one
- `config set-key` saves the organization of the new key with `--verify`, and otherwise removes the saved one, which may be a different organization
- `probe create`, `probe import`, `probe wizard` and `setup` check every 60 seconds when you set no interval, or at your plan's minimum if that is longer. Before, they always asked for 60 seconds, which some plans refuse
- Check intervals can be 15 to 300 seconds, as the API accepts. The commands refused 15 and offered up to 3600
- `team invitations` and `team invite`: the invitation code is no longer shown
- Refactored output package to use atomic.Value for thread-safe globals (Task #8199)
- Refactored telemetry flush into signal handler cleanup chain (Task #8210)

### Fixed

- `probe update --regions` now also changes a probe that runs in all regions
- `mute list` and `maintenance list` show SCHEDULED instead of EXPIRED for a mute or window that starts later (stackeye-8046)
- `probe create`, `probe import`, `probe wizard` and `setup` can create probes again. The API needs to know which device or service a probe belongs to, and the commands didn't send one. Name it with `--device` or `--service`, or in the import file. Otherwise a new service is created and named after the probe
- `STACKEYE_API_KEY` and `STACKEYE_API_URL` work for every command, with no saved settings needed, as the documentation says. Before, only `setup` read the key and the others stopped with "no context configured" or used the saved key. `whoami` shows when the key comes from the environment, and `org switch` refuses to run then
- `api-key create`, `probe deps list` and `probe deps tree` follow `-o json` and `-o yaml`. They always printed the table
- `api-key create --permissions` works again. It takes the API's names, such as `probes:read,alerts:read`; before, every value was refused. A key created without permissions now comes with a note that it can do almost nothing
- `private-region rotate-key` and `private-region revoke` are gone, because private regions no longer have bootstrap keys. Use `enrollment-key create --capability private_relay --private-region <id>`, `enrollment-key rotate` and `enrollment-key revoke`
- `agent list` and `agent get` show whether an agent is online or offline. Before, every agent was "inactive" (stackeye-8180)
- Use GetReleaseByTag for specific version downloads (Task #7115)
- ProgressBar integration tests and stderr pipe detection (Task #8198)
- Excessive timeout warning for typo detection (Task #8209)

## [0.2.0-rc.2] - 2026-02-01

### Added

- Scoop manifest support for Windows package management (Task #7138)

## [0.2.0-rc.1] - 2026-02-01

### Added

- Wasabi S3 distribution for CLI binaries
- Homebrew tap push in release workflow (may fail silently)

### Changed

- Release workflow uses AWS CLI for Wasabi upload instead of GoReleaser blobs
- Release workflow switched to GitHub-hosted runner

## [0.1.0-alpha.2] - 2026-02-01

### Added

- Homebrew tap integration for macOS package management (Task #7137)
- API key auth support for CI/CD automation (Task #7948)
- Setup wizard command with unit tests
- Probe dependencies add command

## [0.1.0-alpha.1] - 2026-01-31

Initial alpha release of StackEye CLI.

### Added

- Core CLI framework using Cobra
- Authentication with `stackeye login` and `stackeye logout`
- Context management with `stackeye context`
- Probe management commands: list, create, delete, enable, disable
- Probe link-channel command for associating notification channels
- Probe deps commands for hierarchical alerting
- Interactive probe wizard command
- Interactive setup wizard command
- Alert management commands: list, ack, resolve
- Notification channel commands: list, create, delete
- Status page commands: list, create, update, delete
- Team management commands: list, add-member, remove-member
- Billing commands: status, invoices (with --download), portal
- Table formatters for consistent output across all commands
- JSON and YAML output formats with `-o json` and `-o yaml`
- Configuration file support (`~/.stackeye/config.yaml`)
- Multiple output formats: table, JSON, YAML
- Bash, Zsh, Fish, and PowerShell completion scripts
- Curl/bash install script for quick installation
- GoReleaser configuration for automated releases

[Unreleased]: https://github.com/StackEye-IO/stackeye-cli/compare/v0.2.0-rc.2...HEAD
[0.2.0-rc.2]: https://github.com/StackEye-IO/stackeye-cli/compare/v0.2.0-rc.1...v0.2.0-rc.2
[0.2.0-rc.1]: https://github.com/StackEye-IO/stackeye-cli/compare/v0.1.0-alpha.2...v0.2.0-rc.1
[0.1.0-alpha.2]: https://github.com/StackEye-IO/stackeye-cli/compare/v0.1.0-alpha.1...v0.1.0-alpha.2
[0.1.0-alpha.1]: https://github.com/StackEye-IO/stackeye-cli/releases/tag/v0.1.0-alpha.1
