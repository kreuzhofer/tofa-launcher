import json
import pathlib
import tempfile
import unittest
from unittest.mock import patch

from macos_sign import notarize, verify_hosted_identity


class HostedIdentityTest(unittest.TestCase):
    def test_requires_matching_imported_certificate_and_usable_identity(self):
        fingerprint = 'A' * 40
        certificate = 'SHA-1 hash: ' + fingerprint
        identity = '  1) ' + fingerprint + ' "Developer ID Application: Example"'
        for certs, identities, error in [
                ('SHA-1 hash: ' + 'B' * 40, '', 'configured fingerprint'),
                (certificate, '0 valid identities found', 'valid signing identity'),
                (certificate, identity, None)]:
            with self.subTest(error=error), patch('subprocess.check_output',
                    side_effect=[certs, identities]) as run:
                if error:
                    with self.assertRaisesRegex(ValueError, error):
                        verify_hosted_identity(fingerprint, '/fixture.keychain-db')
                else:
                    verify_hosted_identity(fingerprint, '/fixture.keychain-db')
                for call in run.call_args_list:
                    self.assertEqual(call.args[0][-1], '/fixture.keychain-db')


class NotarizationTest(unittest.TestCase):
    def test_requires_an_accepted_submission(self):
        with tempfile.TemporaryDirectory() as tmp:
            archive = pathlib.Path(tmp) / 'mac.zip'
            for status in ('Accepted', 'Invalid', 'In Progress'):
                response = json.dumps({'status': status, 'id': 'submission-123'})
                with self.subTest(status=status), patch('subprocess.check_output', return_value=response) as run:
                    if status == 'Accepted':
                        notarize(archive, [])
                    else:
                        with self.assertRaisesRegex(ValueError, 'submission-123'):
                            notarize(archive, [])
                    self.assertIn('--wait', run.call_args.args[0])


if __name__ == '__main__':
    unittest.main()
