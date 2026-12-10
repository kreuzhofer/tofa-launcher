"""Run native release CLI checks on Windows, with no account, inference, or persistent install."""
import argparse
import ctypes
import json
import multiprocessing
import os
from pathlib import Path
import subprocess
import tempfile
import time

from windows_candidate import MACHINE_TYPES, verify_candidate


def native_arch():
    process_machine = ctypes.c_ushort()
    native_machine = ctypes.c_ushort()
    if not ctypes.windll.kernel32.IsWow64Process2(ctypes.c_void_p(-1), ctypes.byref(process_machine),
                                                 ctypes.byref(native_machine)):
        raise ctypes.WinError()
    return next(arch for arch, machine in MACHINE_TYPES.items() if machine == native_machine.value)


def check_picker(binary, env):
    # Own a private console even when invoked by SSH, CI, or a guest agent.
    # Only this helper process detaches from its inherited console.
    import msvcrt
    kernel = ctypes.windll.kernel32
    kernel.FreeConsole()
    if not kernel.AllocConsole():
        raise ctypes.WinError()
    try:
        with open('CONIN$', 'rb') as keyboard, open('CONOUT$', 'wb') as screen:
            child = subprocess.Popen([binary], stdin=keyboard, stdout=screen, stderr=screen, env=env,
                                     cwd=env['LOCALAPPDATA'])
            try:
                deadline = time.monotonic() + 15
                while child.poll() is None and time.monotonic() < deadline:
                    # Reopen the active screen buffer after TOFA switches to its picker.
                    active = os.open('CONOUT$', os.O_RDONLY | os.O_BINARY)
                    try:
                        handle = ctypes.c_void_p(msvcrt.get_osfhandle(active))
                        buffer = ctypes.create_unicode_buffer(8192)
                        count = ctypes.c_ulong()
                        if not kernel.ReadConsoleOutputCharacterW(handle, buffer, len(buffer), 0, ctypes.byref(count)):
                            raise ctypes.WinError()
                        if 'Choose an app' in buffer.value and 'Codex CLI' in buffer.value:
                            return
                    finally:
                        os.close(active)
                    time.sleep(.1)
                raise RuntimeError('app picker did not display Codex CLI')
            finally:
                child.kill()
                child.wait(timeout=10)
    finally:
        kernel.FreeConsole()


def run(binary, sums, version):
    arch = native_arch()
    asset = f'tofa_{version}_windows_{arch}.exe'
    digests = [line.split()[0] for line in sums.read_text().splitlines()
               if len(line.split()) == 2 and line.split()[1] == asset]
    if len(digests) != 1:
        raise ValueError(f'expected exactly one checksum for {asset}')
    verify_candidate(binary, {'sha256': digests[0]}, arch)
    checks = []
    with tempfile.TemporaryDirectory() as directory:
        store = Path(directory) / 'tofa'
        store.mkdir()
        env = dict(os.environ, LOCALAPPDATA=directory, PATH=str(Path(os.environ['SystemRoot']) / 'System32'))
        def check(name, args, expected_exit, text):
            result = subprocess.run([binary, *args], env=env, cwd=directory, stdin=subprocess.DEVNULL,
                                    capture_output=True, timeout=20)
            output = (result.stdout + result.stderr).decode('utf-8', errors='replace')
            if result.returncode != expected_exit or text not in output:
                raise RuntimeError(f'{name}: exit {result.returncode}, expected {text!r}: {output[:300]}')
            checks.append(name)

        check('version', ['--version'], 0, 'tofa ' + version)
        check('help', ['--help'], 0, 'tofa launch codex')
        check('unconfigured doctor', ['doctor'], 1, 'no saved login')
        check('noninteractive selection', ['launch', 'codex'], 1, 'noninteractive launch requires --model')
        ref = 'a' * 32
        (store / 'config.yml').write_text(f"version: 1\nproject_id: fixture\ncredential_backend: file\ncredential_ref: '{ref}'\n")
        (store / 'credentials.yml').write_text(f"'{ref}': synthetic-key\n")
        # Replace the entire fixture DACL. Hosted runners can create files with
        # explicit entries that removing inheritance alone leaves in place.
        acl_script = """
        $ErrorActionPreference = 'Stop'
        $sid = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
        foreach ($name in 'config.yml', 'credentials.yml') {
            $acl = New-Object System.Security.AccessControl.FileSecurity
            $acl.SetSecurityDescriptorSddlForm("D:P(A;;FA;;;$sid)")
            [IO.File]::SetAccessControl((Join-Path $env:TOFA_FIXTURE_DIR $name), $acl)
        }
        """
        subprocess.run(['powershell.exe', '-NoProfile', '-NonInteractive', '-Command', acl_script],
                       env=dict(os.environ, TOFA_FIXTURE_DIR=str(store)), check=True, timeout=30)
        check('explicit model without client', ['launch', 'codex', '--model', 'moonshotai/Kimi-K3'],
              1, 'Codex CLI not found on PATH')
        picker = multiprocessing.Process(target=check_picker, args=(binary, env))
        picker.start()
        picker.join(timeout=30)
        if picker.is_alive():
            picker.kill()
            picker.join()
        if picker.exitcode != 0:
            raise RuntimeError('interactive picker check failed')
        checks.append('interactive app picker')
    return {'version': version, 'architecture': arch, 'sha256': digests[0], 'passed': checks}


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--binary', type=Path, required=True)
    parser.add_argument('--sums', type=Path, required=True)
    parser.add_argument('--version', required=True)
    args = parser.parse_args()
    print(json.dumps(run(args.binary.resolve(), args.sums, args.version)))
