import importlib.util
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location('guard', Path(__file__).resolve().parents[2]/'packaging/fnos/scripts/upgrade-guard.py')
g = importlib.util.module_from_spec(spec)
spec.loader.exec_module(g)


class UpgradeGuard(unittest.TestCase):
    def exercise(self, failures):
        state = {'image': 'new', 'time': 0, 'retries': 0}
        def sleep(seconds):
            state['time'] += seconds
        def restore(*args):
            state['image'] = 'old'
            state['retries'] += 1
        with patch.object(g.time,'sleep',sleep), patch.object(g.time,'monotonic',lambda:state['time']), \
                patch.object(g,'inspect',lambda:{'Image':state['image'],'Id':'candidate'}), \
                patch.object(g,'health',lambda app:state['time']>=failures), patch.object(g,'proxy_test',return_value=False), \
                patch.object(g,'rollback',restore),patch.object(g,'notify') as notify:
            g.watch(None,None,None,{'Image':'old','Id':'old'},'new')
            self.assertEqual(notify.call_count,1)
        return state['retries']

    def test_internet_failure_alone_does_not_rollback(self):
        self.assertEqual(self.exercise(10),0)

    def test_persistent_local_failure_rolls_back_once(self):
        self.assertEqual(self.exercise(125),1)

    def test_changed_archive_blocks_restore(self):
        with tempfile.TemporaryDirectory() as tmp:
            f=Path(tmp)/'test'
            f.write_bytes(b'good')
            checks={'test':g.sha(f)}
            g.verify(Path(tmp),checks)
            f.write_bytes(b'bad')
            with self.assertRaises(RuntimeError):
                g.verify(Path(tmp),checks)

if __name__=='__main__':
    unittest.main()
