// Self-hosted Renovate global config (stackeye-7253). Replaces Dependabot version updates for
// stackeye-cli, which is PUBLIC: GitHub never runs Dependabot on self-hosted runners for public
// repositories, and the owner rule is that every job runs on our ARC runners.
// Owner decision 2026-12-15, verbatim: "Replace with our own job (Recommended)".
//
// Mirrors .github/dependabot.yml: gomod (prefix "deps", limit 10, label dependencies) and
// github-actions (prefix "ci", limit 5, labels dependencies + ci), weekly on Monday (the workflow cron).
// homebrew-tap and scoop-bucket are not listed: they have no dependabot.yml and no manifest any
// Dependabot ecosystem reads, so Dependabot never ran a job there.
module.exports = {
  platform: 'github',
  repositories: ['StackEye-IO/stackeye-cli'],
  onboarding: false,
  requireConfig: 'optional',
  // Go commands must see the pool's GOPROXY (in-cluster Athens) / GONOSUMDB and the token below.
  exposeAllEnv: true,
  // Run Go and npm tooling from the runner image (no container, no downloads of tools).
  binarySource: 'global',
  enabledManagers: ['gomod', 'github-actions'],
  postUpdateOptions: ['gomodTidy'],
  dependencyDashboard: false,
  prHourlyLimit: 0,
  // The stackeye-agent App has no vulnerability_alerts permission, so Renovate cannot read Dependabot
  // alerts. Security fixes arrive through the weekly version updates; alerts stay on in GitHub.
  vulnerabilityAlerts: { enabled: false },
  packageRules: [
    {
      matchManagers: ['gomod'],
      commitMessagePrefix: 'deps:',
      labels: ['dependencies'],
      prConcurrentLimit: 10,
    },
    {
      // The SDK is replaced with a local path in go.mod; it is not a registry dependency.
      matchManagers: ['gomod'],
      matchPackageNames: ['github.com/StackEye-IO/stackeye-go-sdk'],
      enabled: false,
    },
    {
      matchManagers: ['github-actions'],
      commitMessagePrefix: 'ci:',
      labels: ['dependencies', 'ci'],
      prConcurrentLimit: 5,
    },
  ],
};
