"""Checksum and executable identity checks shared by host staging and guest probe."""
import hashlib
import struct


MACHINE_TYPES = {'amd64': 0x8664, 'arm64': 0xAA64}


def verify_candidate(path, expected, arch='arm64'):
    machine = MACHINE_TYPES[arch]
    if path.is_symlink() or not path.is_file():
        raise ValueError('invalid_candidate')
    data = path.read_bytes()
    if hashlib.sha256(data).hexdigest() != expected['sha256']:
        raise ValueError('candidate_checksum_mismatch')
    if len(data) < 64 or data[:2] != b'MZ':
        raise ValueError(f'candidate_not_{arch}')
    offset = struct.unpack_from('<I', data, 60)[0]
    if (offset + 6 > len(data) or data[offset:offset + 4] != b'PE\0\0'
            or struct.unpack_from('<H', data, offset + 4)[0] != machine):
        raise ValueError(f'candidate_not_{arch}')
    return data
