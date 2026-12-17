import importlib.util
from pathlib import Path
import unittest

spec = importlib.util.spec_from_file_location('classify', Path(__file__).with_name('classify-changes.py'))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)

class ClassificationTest(unittest.TestCase):
    def test_documentation(self):
        self.assertFalse(module.requires_full(['README.md', 'docs/architecture.md', 'docs/standards/guides/a.md'], 'pull_request', True))
    def test_code_configuration_and_unknown(self):
        for path in ['internal/ui/forms.go', 'pkg/services/task.go', 'Makefile', 'hack/project.mk', 'scripts/check-docs.py', '.github/workflows/build.yml', '.golangci.yml', 'new directory/file.md', 'docs/run.sh', 'connectors/github-issues/internal/connector/edit.go', 'connectors/protocol/go.mod']:
            with self.subTest(path=path):
                self.assertTrue(module.requires_full([path], 'pull_request', True))
    def test_tag_dispatch_and_missing_base(self):
        for event in ['tag', 'workflow_dispatch']:
            self.assertTrue(module.requires_full(['README.md'], event, True))
        self.assertTrue(module.requires_full(['README.md'], 'push', False))
        self.assertTrue(module.requires_full([], 'push', True))
    def test_pi_packaging_smoke(self):
        self.assertTrue(module.requires_pi_smoke(['packaging/darwin/pi_runtime.py'], 'pull_request', True))
        self.assertTrue(module.requires_pi_smoke(['packaging/darwin/pi/NOTICE.txt'], 'pull_request', True))
        self.assertTrue(module.requires_pi_smoke([], 'pull_request', False))
        self.assertTrue(module.requires_pi_smoke(['packaging/mygo/go126.patch'], 'pull_request', True))
        self.assertTrue(module.requires_pi_smoke(['hack/project.mk'], 'pull_request', True))
        self.assertFalse(module.requires_pi_smoke(['docs/workbench.md'], 'pull_request', True))
        self.assertFalse(module.requires_pi_smoke(['core/pkg/integrations/workbench_pi.go'], 'pull_request', True))
        self.assertFalse(module.requires_pi_smoke(['packaging/darwin/pi_runtime.py'], 'push', True))

    def test_rename_and_deleted_paths(self):
        # git --no-renames yields both the deleted old path and the added new one.
        self.assertTrue(module.requires_full(['internal/old.go', 'docs/old.md'], 'pull_request', True))
        self.assertFalse(module.requires_full(['docs/old name.md', 'docs/new name.md'], 'pull_request', True))

if __name__ == '__main__':
    unittest.main()
