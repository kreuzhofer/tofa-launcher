# macOS release signing

Run the setup once from an interactive Terminal on the Mac that will sign local
builds. You need full Xcode, an authenticated GitHub CLI with admin access to
kreuzhofer/tofa-launcher, and the Apple Developer Program team whose name should
appear on public TOFA binaries.

```sh
bash scripts/setup-macos-signing.sh
```

1. In Xcode → Settings → Accounts (Apple Accounts on newer versions), choose
   the publishing team → Manage Certificates. Select a locally held **Developer
   ID Application** identity. The Account Holder can create one using the plus
   button. Control-click the identity → Export Certificate, save the password-
   protected .p12 outside the checkout, and enter its absolute path and export
   password at the wizard prompts. [Apple certificate roles](https://developer.apple.com/help/account/certificates/create-developer-id-certificates/) · [Xcode export instructions](https://developer.apple.com/documentation/xcode/sharing-your-teams-signing-certificates)
2. In App Store Connect → Users and Access → Integrations → App Store Connect
   API → Team Keys, generate a dedicated Developer-role key for TOFA. The
   Account Holder can request API access if this team has never enabled it.
   Download the .p8 while it is available and enter its absolute path, Key ID,
   and Issuer ID. The wizard validates the credentials with Apple and saves
   the local Keychain profile named `tofa-notary`. Team keys have team-wide
   scope within their role. [Apple API key setup](https://developer.apple.com/help/app-store-connect/get-started/app-store-connect-api/)
3. In repository Settings → Rules → Rulesets, restrict creation, updates and
   deletion of release tags matching `v*` to trusted release maintainers.
   Review the repository name in the wizard and confirm it. The wizard
   configures the `macos-signing` environment for matching tags and encrypts
   the signing inputs as environment secrets using GitHub CLI. Rerun after
   credential rotation or if an upload is interrupted. Keep secure backups
   of both exports and the export password. [GitHub environment protection](https://docs.github.com/en/actions/reference/workflows-and-actions/deployments-and-environments)

For a local release candidate, choose its version and a fresh output directory.
Apple requires network access. The first use of the signing private key may
prompt for Keychain authorization for Apple's codesign executable.

```sh
version=v0.0.0-local.1
sh scripts/build.sh "$version"
python3 scripts/macos_sign.py "$version" dist signed-dist
```

For CI, push the usual release tag after merging the workflow. The hosted Mac
imports the identity into a temporary keychain, signs both architectures,
submits one ZIP to Apple, and records the submission ID. Native checks and
publication consume the same candidate and its updated checksums. Gatekeeper
can retrieve the notarization ticket online for the standalone binaries.
[Apple notarization workflow](https://developer.apple.com/documentation/security/customizing-the-notarization-workflow/) · [GitHub signing on macOS runners](https://docs.github.com/en/actions/use-cases-and-examples/deploying/installing-an-apple-certificate-on-macos-runners-for-xcode-development)
