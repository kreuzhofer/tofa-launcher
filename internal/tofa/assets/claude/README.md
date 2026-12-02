# Translation dependency

nconnect.mjs contains the MIT-licensed NConnect Claude translation code and model definitions at commit 30d3c4906ce876b030c44204af11f794cc149037. LICENSE and the distribution notices contain its license. server.mjs is the TOFA entry point. Production uses Node.js; rebuilding the pinned dependency uses Bun 1.4.4. Use a disposable clone:

```sh
git clone https://github.com/Studio1-OSS/nconnect.git
cd nconnect
git checkout --detach 30d3c4906ce876b030c44204af11f794cc149037
mkdir -p node_modules/@nconnect
ln -s ../../packages/models node_modules/@nconnect/models
bun build packages/models/src/index.ts --target=node --outdir=packages/models/dist
cat > tofa-entry.ts <<'ENTRY'
export {handleProxyRequest} from './packages/cli/src/lib/claude/proxy';
export {resolveClaudeModel} from './packages/cli/src/lib/claude/defaults';
ENTRY
git apply /path/to/tofa/internal/tofa/assets/claude/single-request.patch
bun build tofa-entry.ts --target=node --outfile=nconnect.mjs
# Expose the pinned catalog mapper for models added since the snapshot.
printf '\nexport { mapApiModel };\n' >> nconnect.mjs
shasum -a 256 nconnect.mjs
```

The expected SHA-256 digest is 2a0ac53d68ba609701e6e7042d9cfb631ac95e58f314d3cbbe4b48618ef9c270.
