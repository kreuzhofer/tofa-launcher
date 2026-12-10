import hashlib
from pathlib import Path
import struct
import tempfile
import unittest

from windows_candidate import verify_candidate


class NativeCandidateTest(unittest.TestCase):
    def test_candidate_must_match_requested_native_architecture(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'candidate.exe'
            for arch, machine, other in [('amd64', 0x8664, 'arm64'), ('arm64', 0xaa64, 'amd64')]:
                with self.subTest(arch=arch):
                    data = bytearray(80)
                    data[:2] = b'MZ'
                    struct.pack_into('<I4sH', data, 60, 64, b'PE\0\0', machine)
                    path.write_bytes(data)
                    expected = {'sha256': hashlib.sha256(data).hexdigest()}
                    self.assertEqual(verify_candidate(path, expected, arch), data)
                    with self.assertRaisesRegex(ValueError, 'candidate_not_' + other):
                        verify_candidate(path, expected, other)


if __name__ == '__main__':
    unittest.main()
