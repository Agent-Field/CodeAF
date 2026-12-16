"""Runner identity is deployment-specific; exercise the existing smoke control/after sections."""
import contextlib
import importlib.util
import io
import os
from pathlib import Path
import unittest
from unittest.mock import patch

class SmokeIdentityTest(unittest.TestCase):
    def test_compose_and_kubernetes_identities(self):
        for identity in ('codeaf-factory', 'runner-0'):
            with self.subTest(identity=identity), patch.dict(os.environ, {'CODEAF_FACTORY_NODE_ID': identity}):
                spec = importlib.util.spec_from_file_location('smoke', Path(__file__).parent.parent / 'scripts/smoke.py')
                smoke = importlib.util.module_from_spec(spec)
                spec.loader.exec_module(smoke)
                ids = ['swe-planner', 'pr-af', identity]
                def af(method, path, *args, **kwargs):
                    if 'workflow-runs' in path:
                        return (200, {'runs': [{}]})
                    if method == 'GET' and path.startswith('/api/v1/executions/'):
                        return (200, {'status': 'running'})  # PR-AF took the review up
                    return (200, {'execution_id': 'fixture'})
                with patch.object(smoke, 'node_ids', return_value=(200, ids)), \
                     patch.object(smoke, 'http', return_value=(200, {})), \
                     patch.object(smoke, 'af', side_effect=af), \
                     patch.object(smoke, 'wait_until', side_effect=lambda predicate, *args: predicate()), \
                     patch.object(smoke.time, 'sleep', lambda seconds: None), \
                     contextlib.redirect_stdout(io.StringIO()):
                    smoke.control()
                    smoke.after()
                self.assertEqual(smoke.failures, 0)

if __name__ == '__main__':
    unittest.main()
