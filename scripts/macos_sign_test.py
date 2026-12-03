import json
import pathlib
import tempfile
import unittest
from unittest.mock import patch

from macos_sign import notarize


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
