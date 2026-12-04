"""Public launcher against isolated Claude Desktop processes, profiles and upstream."""
from concurrent.futures import ThreadPoolExecutor
import fcntl
import http.client
import threading
import json
import os
import time
import uuid
import urllib.error
import urllib.request
import platform
import subprocess
import sys
import unittest

from picker_test import reviewed_model_coverage, GLM, KIMI, ROOT, PickerFixture


@unittest.skipUnless(sys.platform == 'darwin' and platform.machine() == 'arm64', 'Apple Silicon Desktop')
class ClaudeDesktopLaunch(PickerFixture):
    claude_desktop_fixture = True

    def setUp(self):
        super().setUp()
        self.bundle = self.home / 'Claude.app'
        resources = self.bundle / 'Contents/Resources'
        resources.mkdir(parents=True)
        (resources / 'app.asar').write_bytes(b'inferenceGatewayBaseUrl inferenceModels labelOverride deploymentMode')
        self.ordinary = self.home / 'Library/Application Support/Claude/claude_desktop_config.json'
        self.ordinary.parent.mkdir(parents=True)
        self.original = b'{ "unrelated" : true }'
        self.ordinary.write_bytes(self.original)
        self.lib = self.ordinary.parents[1] / 'Claude-3p/configLibrary'
        self.running = self.home / 'running'

    def active_profile(self):
        profile_id = json.loads((self.lib / '_meta.json').read_text())['appliedId']
        return json.loads((self.lib / (profile_id + '.json')).read_text())

    def send(self, profile, messages, tools=None, token=None, session="a634d4ea-c6c4-420d-a07e-b592de92eb35"):
        body = {'model': profile['inferenceModels'][0]['name'], 'messages': messages,
                'metadata': {'user_id': json.dumps({'session_id': session})},
                'max_tokens': 64, 'stream': True}
        if tools:
            body['tools'] = tools
        request = urllib.request.Request(profile['inferenceGatewayBaseUrl'] + '/v1/messages',
                 json.dumps(body).encode(), {'Authorization': 'Bearer ' + (token or profile['inferenceGatewayApiKey']),
                                            'Content-Type': 'application/json'})
        with urllib.request.urlopen(request, timeout=5) as response:
            return response.read()

    def test_both_pickers_match_frozen_project(self):
        rows = reviewed_model_coverage()
        self.models = [model for model, _, _ in rows]
        cli = self.home / 'claude'
        cli.write_text('#!/bin/sh\nexit 1\n')
        cli.chmod(0o700)
        for target in ('claude', 'claude-desktop'):
            self.start(['launch', target])
            self.read_until('[ Ready 24 ]   Unavailable 1')
            for status in ('Ready', 'Unavailable'):
                if status == 'Unavailable':
                    os.write(self.master, b'\t')
                ids = sorted(model for model, _, choice in rows if choice == status)
                for index, model in enumerate(ids):
                    if index:
                        os.write(self.master, b'\x1b[B')
                    self.wait_for_screen(lambda lines: model in [line.strip() for line in lines])
            os.write(self.master, b'\x03')
            self.finish(1)
        self.assertFalse(any(body is not None for _, _, body in self.requests))

    def test_scripted_desktop_selection_matches_frozen_project(self):
        rows = reviewed_model_coverage()
        self.models = [model for model, _, _ in rows]
        self.running.touch()
        for model, _, status in rows:
            # Successful selection reaches the running-app handoff, before any
            # profile mutation. Scripted launches require the user to quit it.
            result = subprocess.run([self.binary, 'launch', 'claude-desktop', '--model', model],
                                    stdin=subprocess.DEVNULL, capture_output=True, text=True, env=self.env)
            if status == 'Ready':
                self.assertIn('quit Claude Desktop', result.stderr, model)
            else:
                self.assertIn(model + ': Claude requires a reviewed relay definition', result.stderr)
        self.assertEqual(len(self.requests), len(rows))
        self.assertTrue(all(body is None for _, _, body in self.requests))

    def test_reviewed_exact_id_translations_dispatch_to_the_selected_flavor(self):
        for model in ('zai-org/GLM-5.4', 'deepseek-ai/DeepSeek-V4.1-Flash-1017-fast', 'google/gemma-3-27b-it'):
            with self.subTest(model=model):
                self.models = [model]
                self.start(['launch', 'claude-desktop', '--model', model])
                self.read_until('gateway ready')
                profile = self.active_profile()
                self.assertIn(model + ' (Token Factory)', profile['inferenceModels'][0]['labelOverride'])
                prompt = [{'role': 'user', 'content': 'private prompt'}]
                self.assertIn(b'message_stop', self.send(profile, prompt, session=str(uuid.uuid4())))
                self.assertEqual(self.requests[-1][2]['model'], model)
                self.running.unlink()
                self.finish()

    def test_explicit_launch_streams_tool_and_followup_then_restores(self):
        self.start(['launch', 'claude-desktop', '--model', GLM])
        self.read_until('gateway ready')
        profile = self.active_profile()
        self.assertIn(GLM + ' (Token Factory)', profile['inferenceModels'][0]['labelOverride'])
        prompt = [{'role': 'user', 'content': 'private prompt'}]
        tools = [{'name': 'TaskCreate', 'input_schema': {'type': 'object'}}]
        reply = self.send(profile, prompt, tools)
        self.assertIn(b'TaskCreate', reply)
        self.assertIn(b'message_stop', reply)
        result = prompt + [
            {'role': 'assistant', 'content': [{'type': 'tool_use', 'id': 'call_23', 'name': 'TaskCreate',
                                               'input': {'name': 'private argument'}}]},
            {'role': 'user', 'content': [{'type': 'tool_result', 'tool_use_id': 'call_23', 'content': 'private result'}]}]
        self.assertIn(b'synthetic reply', self.send(profile, result, tools))
        followup = result + [{'role': 'assistant', 'content': 'synthetic reply'}, {'role': 'user', 'content': 'followup'}]
        self.assertIn(b'message_stop', self.send(profile, followup, tools))
        upstream = [r for r in self.requests if r[2] is not None]
        self.assertEqual([r[2]['model'] for r in upstream], [GLM] * 3)
        self.assertIn('private result', json.dumps(upstream[-1][2]['messages']))
        self.running.unlink()
        self.finish()
        self.assertEqual(self.ordinary.read_bytes(), self.original)
        log, = (self.store / 'diagnostics/claude-desktop').glob('session-*.jsonl')
        data = log.read_text()
        rows = [json.loads(line) for line in data.splitlines()]
        self.assertTrue(any(row.get('phase') == 'restored' for row in rows))
        self.assertEqual(len([r for r in rows if r.get('request_class') == 'user_turn' and r['complete']]), 3)
        for marker in ('private prompt', 'private argument', 'private result', 'synthetic-key', str(self.home),
                       profile['inferenceGatewayApiKey']):
            self.assertNotIn(marker, data)

    def test_killed_launch_retires_access_and_next_model_declines_old_conversation(self):
        self.start(['launch', 'claude-desktop', '--model', GLM])
        self.read_until('gateway ready')
        first = self.active_profile()
        prompt = [{'role': 'user', 'content': 'private prompt'}]
        self.assertIn(b'synthetic reply', self.send(first, prompt))
        self.process.kill()
        self.process.wait(timeout=5)
        # Restoration writes ordinary settings before the independent recovery
        # process releases its lease. Wait for both before the next launch.
        lease = self.home / 'Library/Application Support/TOFA/claude-desktop-recovery/lease'
        with lease.open('rb') as file:
            for _ in range(100):
                if self.ordinary.read_bytes() == self.original and not self.running.exists():
                    try:
                        fcntl.flock(file, fcntl.LOCK_SH | fcntl.LOCK_NB)
                        break
                    except BlockingIOError:
                        pass
                time.sleep(.05)
            else:
                self.fail('Claude Desktop did not finish recovery and release its lease')
        self.assertEqual(self.ordinary.read_bytes(), self.original)
        self.assertFalse(self.running.exists())
        with self.assertRaises(urllib.error.URLError):
            self.send(first, prompt)
        self.start(['launch', 'claude-desktop', '--model', KIMI])
        self.read_until('gateway ready')
        second = self.active_profile()
        self.assertEqual(first['inferenceModels'][0]['name'], second['inferenceModels'][0]['name'])
        history = prompt + [{'role': 'assistant', 'content': 'synthetic reply'}, {'role': 'user', 'content': 'followup'}]
        with self.assertRaises(urllib.error.HTTPError) as rejected:
            self.send(second, history)
        self.assertEqual(rejected.exception.code, 409)
        rejected.exception.close()
        with self.assertRaises(urllib.error.HTTPError) as retired:
            self.send(second, prompt, token=first['inferenceGatewayApiKey'])
        self.assertEqual(retired.exception.code, 401)
        retired.exception.close()
        self.assertIn(b'message_stop', self.send(second, prompt, session=str(uuid.uuid4())))
        self.assertEqual([r[2]['model'] for r in self.requests if r[2]], [GLM, KIMI])
        self.running.unlink()
        self.finish()

    def test_interrupted_first_answer_cannot_retry_into_another_launch(self):
        prompt = [{'role': 'user', 'content': 'interrupted first turn'}]
        self.start(['launch', 'claude-desktop', '--model', GLM])
        self.read_until('gateway ready')
        self.awaiting_answer = threading.Event()
        self.release_upstream = threading.Event()
        with ThreadPoolExecutor(max_workers=1) as pool:
            pending = pool.submit(self.send, self.active_profile(), prompt)
            try:
                self.assertTrue(self.awaiting_answer.wait(4))
                self.process.kill()
                self.process.wait(timeout=5)
                with self.assertRaises((http.client.RemoteDisconnected, ConnectionResetError, urllib.error.URLError)):
                    pending.result(timeout=5)
            finally:
                self.release_upstream.set()
        subprocess.run([self.binary, 'recover', 'claude-desktop'], env=self.env, check=True, timeout=15)
        self.assertEqual(self.ordinary.read_bytes(), self.original)
        self.assertFalse(self.running.exists())
        self.start(['launch', 'claude-desktop', '--model', KIMI])
        self.read_until('gateway ready')
        profile = self.active_profile()
        with self.assertRaises(urllib.error.HTTPError) as rejected:
            self.send(profile, prompt)
        self.assertEqual(rejected.exception.code, 409)
        rejected.exception.close()
        self.assertEqual([body['model'] for _, _, body in self.requests if body], [GLM])
        self.assertIn(b'message_stop', self.send(profile, prompt, session=str(uuid.uuid4())))
        self.running.unlink()
        self.finish()

    def respond(self, handler, body):
        if hasattr(self, 'awaiting_answer') and not self.release_upstream.is_set():
            self.awaiting_answer.set()
            self.release_upstream.wait(10)
            return
        handler.send_response(200)
        handler.send_header('Content-Type', 'text/event-stream')
        handler.end_headers()
        if body.get('tools') and not any(msg['role'] == 'tool' for msg in body['messages']):
            delta = {'tool_calls': [{'index': 0, 'id': 'call_23', 'type': 'function',
                      'function': {'name': 'TaskCreate', 'arguments': '{"name":"private argument"}'}}]}
            reason = 'tool_calls'
        else:
            delta, reason = {'content': 'synthetic reply'}, 'stop'
        event = {'choices': [{'index': 0, 'delta': delta, 'finish_reason': reason}]}
        handler.wfile.write(('data: '+json.dumps(event)+'\n\ndata: [DONE]\n\n').encode())

    def test_explicit_acl_survives_launch_and_recovery(self):
        subprocess.run(['/bin/chmod', '+a', 'everyone allow readattr', self.ordinary], check=True)
        def acl():
            return subprocess.check_output(['/bin/ls', '-lde', self.ordinary]).splitlines()[1:]
        original_acl = acl()
        self.assertTrue(original_acl)
        self.start(['launch', 'claude-desktop', '--model', GLM])
        self.read_until('gateway ready')
        self.assertEqual(acl(), original_acl)
        self.running.unlink()
        self.finish()
        self.assertEqual(acl(), original_acl)

    def test_oversized_generated_settings_declined_before_profile_write(self):
        # The input fits, but adding the deployment selector exceeds 16 MiB.
        original = b'{"value":"' + b'x' * (16 * 1024 * 1024 - 20) + b'"}'
        self.ordinary.write_bytes(original)
        self.running.touch()
        self.start(['launch', 'claude-desktop', '--model', GLM])
        self.read_until('Save your work')
        os.write(self.master, b'y\n')
        self.finish(1)
        self.assertTrue(self.running.exists())
        self.assertEqual(self.ordinary.stat().st_size, len(original))
        self.assertEqual(self.ordinary.read_bytes(), original)
        self.assertFalse(self.lib.exists())

    def test_recovery_preserves_deleted_ordinary_settings(self):
        self.start(['launch', 'claude-desktop', '--model', GLM])
        self.read_until('gateway ready')
        self.ordinary.unlink()
        self.running.unlink()
        self.finish()
        self.assertFalse(self.ordinary.exists())

    def test_missing_app_policy_model_and_startup_refusal(self):
        base = [self.binary, 'launch', 'claude-desktop', '--model']
        def rejected(model, expected):
            result = subprocess.run([*base, model], stdin=subprocess.DEVNULL, capture_output=True,
                                    text=True, timeout=10, env=self.env)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn(expected, result.stderr)
            self.assertEqual(self.ordinary.read_bytes(), self.original)
            self.assertFalse(self.running.exists())
            self.assertFalse(any(body is not None for _, _, body in self.requests))
        rejected('unknown/missing', 'not available')
        rejected('mid/unknown-model', 'metadata')
        managed = self.home / 'managed'
        managed.touch()
        rejected(GLM, 'managed policy')
        managed.unlink()
        (self.home / 'refuse').touch()
        rejected(GLM, 'refused startup')
        archived = self.home / 'Moved.app'
        self.bundle.rename(archived)
        rejected(GLM, 'install Claude Desktop')
        archived.rename(self.bundle)
        (self.bundle / 'Contents/Resources/app.asar').write_bytes(b'changed app layout')
        rejected(GLM, 'missing gateway profile support')

    def test_restart_honors_shutdown_save_and_rejects_overlapping_launch(self):
        self.running.touch()
        final_native_config = b'{"unrelated":"saved by app on quit"}'
        (self.home / 'flush-on-quit').write_bytes(final_native_config)
        self.start(['launch', 'claude-desktop', '--model', GLM])
        self.read_until('Save your work')
        os.write(self.master, b'y\n')
        self.read_until('gateway ready')
        profile = self.active_profile()
        second = subprocess.run([self.binary, 'launch', 'claude-desktop', '--model', KIMI],
                                stdin=subprocess.DEVNULL, capture_output=True, text=True, env=self.env, timeout=10)
        self.assertNotEqual(second.returncode, 0)
        self.assertTrue(self.running.exists())
        self.assertEqual(self.active_profile(), profile)
        self.assertFalse(any(body is not None for _, _, body in self.requests))
        self.running.unlink()
        self.finish()
        self.assertEqual(self.ordinary.read_bytes(), final_native_config)

    def test_startup_profile_rewrite_blocks_gateway_activation(self):
        (self.home / 'rewrite-at-start').touch()
        result = subprocess.run([self.binary, 'launch', 'claude-desktop', '--model', GLM],
                                stdin=subprocess.DEVNULL, capture_output=True, text=True, env=self.env, timeout=10)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('deploymentMode', result.stderr)
        self.assertNotIn('gateway ready', result.stdout)
        self.assertFalse(self.running.exists())
        self.assertFalse(any(body is not None for _, _, body in self.requests))
        self.assertEqual(json.loads(self.ordinary.read_text())['deploymentMode'], 'changed-after-launch')

    def test_explicit_picker_and_save_handoff_cancel(self):
        self.running.touch()
        self.start(['launch', 'claude-desktop'])
        self.read_until('selected main model')
        os.write(self.master, b'\x1b')
        self.finish(1)
        self.assertTrue(self.running.exists())
        self.start(['launch', 'claude-desktop'])
        self.read_until('selected main model')
        os.write(self.master, b'glm-5.3-flash\r')
        self.read_until('Save your work')
        os.write(self.master, b'n\n')
        self.finish(1)
        self.assertTrue(self.running.exists())
        self.assertEqual(self.ordinary.read_bytes(), self.original)
        self.assertFalse(any(body is not None for _, _, body in self.requests))

    def test_bare_picker_selects_desktop_and_model(self):
        self.start([])
        self.read_until('Experimental Claude Desktop')
        os.write(self.master, b'claude desktop\r')
        self.read_until('selected main model')
        os.write(self.master, b'glm-5.3-flash\r')
        self.read_until('gateway ready')
        self.assertIn(GLM.encode() + b' (Token Factory)', self.output)
        self.running.unlink()
        self.finish()
        self.assertEqual(self.ordinary.read_bytes(), self.original)

    def test_managed_pointer_preserves_running_app(self):
        self.lib.mkdir(parents=True)
        meta = self.lib / '_meta.json'
        meta.write_text('{"hybridPointer":"admin"}')
        self.running.touch()
        self.start(['launch', 'claude-desktop', '--model', GLM])
        self.read_until('Save your work')
        os.write(self.master, b'y\n')
        self.read_until('managed deployment pointer')
        self.finish(1)
        self.assertTrue(self.running.exists())
        self.assertEqual(self.ordinary.read_bytes(), self.original)
        self.assertEqual(meta.read_text(), '{"hybridPointer":"admin"}')
        self.assertFalse(any(body is not None for _, _, body in self.requests))

    def assert_rejection_preserves_running_app(self, reason):
        self.running.touch()
        self.start(['launch', 'claude-desktop', '--model', GLM])
        self.read_until('Save your work')
        os.write(self.master, b'y\n')
        self.read_until(reason)
        self.finish(1)
        self.assertTrue(self.running.exists())
        self.assertEqual(self.ordinary.read_bytes(), self.original)
        self.assertFalse(any(body is not None for _, _, body in self.requests))

    def test_occupied_recovery_agent_preserves_running_app(self):
        agent = self.home / 'Library/LaunchAgents/org.tofa.claude-desktop-recovery.plist'
        agent.parent.mkdir(parents=True)
        agent.write_bytes(b'other owner')
        self.assert_rejection_preserves_running_app('already occupied')
        self.assertEqual(agent.read_bytes(), b'other owner')

    def test_unwritable_profile_preserves_running_app(self):
        directory = self.ordinary.parent
        self.addCleanup(directory.chmod, directory.stat().st_mode)
        directory.chmod(0o500)
        self.assert_rejection_preserves_running_app('writable profile directory')

    def test_invalid_profile_entry_preserves_running_app(self):
        self.lib.mkdir(parents=True)
        meta = self.lib / '_meta.json'
        meta.write_text('{"entries":[{"id":42}]}')
        self.assert_rejection_preserves_running_app('profile entr')
        self.assertEqual(meta.read_text(), '{"entries":[{"id":42}]}')

    def test_scripts_require_explicit_model(self):
        result = subprocess.run([self.binary, 'launch', 'claude-desktop'], input='', text=True,
                                capture_output=True, env=self.env, timeout=10)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('requires --model ID', result.stderr)
        self.assertEqual(self.ordinary.read_bytes(), self.original)
        self.assertEqual(self.requests, [])


if __name__ == '__main__':
    unittest.main()
