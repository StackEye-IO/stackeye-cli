// Self-hosted Renovate global config (stackeye-7253). Replaces Dependabot version updates for
// stackeye-cli, which is PUBLIC: GitHub never runs Dependabot on self-hosted runners for public
// repositories, and the owner rule is that every job runs on our ARC runners.
// Owner decision 2026-12-15, verbatim: "Replace with our own job (Recommended)".
//
// Mirrors .github/dependabot.yml: gomod (prefix "deps", limit 10, label dependencies) and
// github-actions (prefix "ci", limit 5, labels dependencies + ci), weekly on Monday (the workflow cron).
// npm covers this job's own lockfile (.github/renovate/). Every Dependabot alert this repository had up to
// 2026-12-23 was for a transitive package in that file, so its full weekly refresh (lockFileMaintenance)
// is what brings in those fixes.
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
  enabledManagers: ['gomod', 'github-actions', 'npm'],
  postUpdateOptions: ['gomodTidy'],
  dependencyDashboard: false,
  prHourlyLimit: 0,
  // Wait 3 days before proposing any new version (Go modules, actions, build tools, npm), so a bad or
  // hijacked release has time to be noticed. An update without a release date waits too.
  minimumReleaseAge: '3 days',
  // The stackeye-agent App has no vulnerability_alerts permission, so Renovate cannot read Dependabot
  // alerts. Security fixes arrive through the weekly version updates; alerts stay on in GitHub.
  vulnerabilityAlerts: { enabled: false },
  // Renovate's default window is Monday before 04:00, and this job starts at 06:30, so it would never run.
  lockFileMaintenance: {
    enabled: true,
    schedule: ['at any time'],
    commitMessagePrefix: 'ci(deps):',
    labels: ['dependencies', 'ci'],
  },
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
    {
      // Renovate itself.
      matchManagers: ['npm'],
      commitMessagePrefix: 'ci(deps):',
      labels: ['dependencies', 'ci'],
      prConcurrentLimit: 5,
      // Look versions up through the mirror that npm uses too (Verdaccio on our runners).
      ...(process.env.NPM_CONFIG_REGISTRY && { registryUrls: [process.env.NPM_CONFIG_REGISTRY] }),
    },
    {
      // The overrides in package.json are chosen by hand to replace vulnerable copies.
      matchManagers: ['npm'],
      matchDepTypes: ['overrides'],
      enabled: false,
    },
  ],
};
