"""Sign and notarize the Darwin release assets on a Mac with a configured identity."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import zipfile

from release import release_version, verify_bundle


def notarize(archive, keychain_args):
    response = subprocess.check_output([
        'xcrun', 'notarytool', 'submit', archive, '--keychain-profile', 'tofa-notary',
        *keychain_args, '--wait', '--output-format', 'json'], text=True)
    receipt = json.loads(response)
    if receipt['status'] != 'Accepted':
        raise ValueError(f"Apple submission {receipt['id']}: {receipt['status']}")
    print(f"Apple accepted submission {receipt['id']}")


def verify_hosted_identity(fingerprint, keychain):
    certificates = subprocess.check_output(
        ['security', 'find-certificate', '-a', '-Z', keychain], text=True)
    if ('SHA-1 HASH: ' + fingerprint.upper()) not in certificates.upper().splitlines():
        raise ValueError('Imported signing certificate does not match the configured fingerprint')
    identities = subprocess.check_output(
        ['security', 'find-identity', '-v', '-p', 'codesigning', keychain], text=True)
    if not any(len(fields) >= 2 and fields[1].upper() == fingerprint.upper()
               for fields in (line.split() for line in identities.splitlines())):
        raise ValueError('Imported certificate matches but is not a valid signing identity; check the key pair, expiry and issuer chain')


def sign(version, source, output):
    release_version(version)
    verify_bundle(source, version)
    if output.resolve().is_relative_to(source.resolve()):
        raise ValueError("Choose an output directory outside the source bundle")
    if output.exists() or output.is_symlink():
        raise ValueError(f"Choose a new output directory: {output}")
    identity = os.environ.get('TOFA_SIGNING_IDENTITY')
    if not identity:
        identity = (Path.home() / '.config/tofa-signing/identity').read_text().strip()
    if not re.fullmatch('[A-Fa-f0-9]{40}', identity):
        raise ValueError("Expected the SHA-1 fingerprint of a Developer ID Application certificate")
    keychain = os.environ.get('TOFA_SIGNING_KEYCHAIN')
    keychain_args = ['--keychain', keychain] if keychain else []
    if keychain:
        verify_hosted_identity(identity, keychain)
    with tempfile.TemporaryDirectory(dir=output.parent) as tmp:
        stage = Path(tmp) / 'candidate'
        shutil.copytree(source, stage)
        archive = Path(tmp) / 'mac.zip'
        with zipfile.ZipFile(archive, 'w', compression=zipfile.ZIP_DEFLATED) as package:
            for arch in ('amd64', 'arm64'):
                binary = stage / f'tofa_{version}_darwin_{arch}'
                binary.chmod(0o755)
                subprocess.run(['codesign', '--force', '--timestamp', '--options', 'runtime',
                                '--identifier', 'io.github.kreuzhofer.tofa', '--sign', identity,
                                *keychain_args, binary], check=True)
                subprocess.run(['codesign', '--verify', '--strict', '-R',
                                '=anchor apple generic and certificate leaf[field.1.2.840.113635.100.6.1.13] exists',
                                binary], check=True)
                package.write(binary, binary.name)
        notarize(archive, keychain_args)
        manifest = stage / 'SHA256SUMS'
        with manifest.open('w') as stream:
            for asset in sorted(stage.iterdir()):
                if asset != manifest:
                    print(hashlib.sha256(asset.read_bytes()).hexdigest(), asset.name, sep='  ', file=stream)
        verify_bundle(stage, version)
        stage.rename(output)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('version')
    parser.add_argument('source', type=Path)
    parser.add_argument('output', type=Path)
    args = parser.parse_args()
    sign(args.version, args.source, args.output)
