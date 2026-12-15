import base64
import gzip
import io
import json
import os
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path
from unittest.mock import patch
from urllib.error import HTTPError
from urllib.parse import parse_qs, urlsplit

import export_figma


PNG = base64.b64decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=')


def node(kind, key, name, *children, **values):
    return dict(type=kind, id=key, name=name, children=list(children), **values)


def frame(key, name='首页', *children, width=1440, height=900, **values):
    return node('FRAME', key, name, *children, absoluteBoundingBox=dict(width=width, height=height), **values)


class ExportTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name) / 'figma-export'
        self.title = node('TEXT', '1:10', '标题', style={'fontFamily': 'Inter', 'fontSize': 18}, characters='首页')
        self.screen = frame('1:1', '首页', frame('1:11', '导航栏', self.title), itemSpacing=16,
                            fills=[{'type': 'SOLID', 'color': {'r': 0, 'g': 0, 'b': 1}}])
        self.first = node('CANVAS', '27:18399', '工作台', self.screen, frame('1:2', '任务列表'))
        self.second = node('CANVAS', '2:0', '项目管理', node('SECTION', '2:1', '迭代',
                           node('SECTION', '2:2', '详情', node('GROUP', '2:3', '组', frame('2:4', '项目详情')))))
        self.data = {'version': 'v1', 'document': node('DOCUMENT', '0:0', '文件', self.first, self.second)}
        self.assets = {}
        self.limited = None
        self.batches = []

    def respond(self, req, timeout):
        url = urlsplit(req.full_url)
        headers = {k.lower(): v for k, v in req.header_items()}
        if url.hostname == 'cdn.example.org':
            self.assertNotIn('x-figma-token', headers)
            return io.BytesIO(self.assets.get(url.path[1:], PNG))
        self.assertEqual(url.hostname, 'api.figma.com')
        self.assertEqual(headers.get('x-figma-token'), 'test-only')
        query = parse_qs(url.query)
        if url.path.startswith('/v1/files/'):
            # Partial file responses can include other pages and component dependencies.
            if 'version' in query:
                self.assertEqual(query['version'], [self.data['version']])
            reply = self.data
        else:
            self.assertTrue(url.path.startswith('/v1/images/'))
            self.assertEqual(query['version'], [self.data['version']])
            ids = query['ids'][0].split(',')
            self.batches.append(ids)
            if self.limited in ids:
                raise HTTPError(req.full_url, 429, 'limited', {'Retry-After': '900'}, None)
            reply = {'images': {k: f'https://cdn.example.org/{k}' if self.assets.get(k, PNG) else None for k in ids}}
        body = io.BytesIO(gzip.compress(json.dumps(reply).encode()))
        body.headers = {'Content-Encoding': 'gzip'}
        return body

    def run_cli(self, *args, status=0):
        self.batches.clear()
        output = io.StringIO()
        argv = ['export_figma.py', '--output', str(self.root), *args]
        with patch.object(export_figma, 'urlopen', self.respond), patch.dict(os.environ, FIGMA_TOKEN='test-only'), \
                patch('sys.argv', argv), redirect_stderr(output), redirect_stdout(output):
            result = export_figma.main()
        self.assertEqual(result, status, output.getvalue())
        self.assertNotIn('test-only', output.getvalue())
        return output.getvalue()

    def records(self):
        return json.loads((self.root / 'manifest.json').read_text(encoding='utf-8'))['frames']

    def test_pages_sections_controls_and_overlapping_states(self):
        self.first['children'] += [frame('1:3', '首页'), frame('1:4', '隐藏', visible=False),
                                   frame('1:5', '弹窗', width=420), node('TEXT', '1:6', '注释')]
        self.run_cli('--by-page', '--batch-size', '3')
        self.assertEqual(self.batches, [['1:1', '1:2', '1:3'], ['1:5', '2:4']])
        self.assertEqual((self.root / '项目管理/迭代/详情/项目详情.png').read_bytes(), PNG)
        self.assertEqual(json.loads((self.root / '工作台/首页.json').read_text(encoding='utf-8')), self.screen)
        self.assertEqual((self.root / '工作台/首页 [1-3].png').read_bytes(), PNG)
        self.first['children'].reverse()
        self.run_cli()
        self.assertEqual(self.batches, [])
        self.assertEqual(self.records()['1:1']['png'], '工作台/首页.png')

    def test_scoped_export_cannot_leak_other_pages_or_retire_existing_pairs(self):
        self.first['children'].append(frame('1:4', '表单', width=999, height=600))
        self.run_cli('--node-id', '27-18399', '--screens-only')
        self.assertEqual(set(self.records()), {'1:1', '1:2'})
        self.run_cli('--node-id', '2:2')
        self.assertEqual(self.batches, [['2:4']])
        self.run_cli('--node-id', '1:4', '--screens-only')
        self.assertEqual(set(self.records()), {'1:1', '1:2', '2:4', '1:4'})
        self.run_cli('--node-id', '1:11')
        self.assertEqual(self.records()['1:11']['png'], '工作台/导航栏.png')
        self.run_cli('--node-id', '51:0', status=1)
        self.assertEqual(self.batches, [])

    def test_only_changed_missing_or_rescaled_images_are_rendered(self):
        self.run_cli()
        self.data['version'] = 'v2'
        self.title['characters'] = '新版首页'
        (self.root / '工作台/任务列表.json').unlink()
        self.run_cli()
        self.assertEqual(self.batches, [['1:1']])
        self.assertEqual(json.loads((self.root / '工作台/任务列表.json').read_text(encoding='utf-8'))['id'], '1:2')
        (self.root / '工作台/首页.png').write_bytes(b'broken')
        (self.root / '工作台/任务列表.png').unlink()
        self.run_cli()
        self.assertEqual(self.batches, [['1:1', '1:2']])
        self.run_cli('--scale', '2', '--node-id', '2:0')
        self.assertEqual(self.batches, [['2:4']])
        self.run_cli('--scale', '2', '--node-id', '2:0', '--force')
        self.assertEqual(self.batches, [['2:4']])

    def test_incomplete_render_preserves_last_good_pair_and_can_resume(self):
        self.run_cli()
        self.screen['itemSpacing'] = 20
        self.first['children'].append(frame('1:3', '新增'))
        self.assets = {'1:1': PNG[:-8], '1:3': None}
        self.run_cli(status=1)
        self.assertEqual((self.root / '工作台/首页.png').read_bytes(), PNG)
        self.assertEqual(json.loads((self.root / '工作台/首页.json').read_text(encoding='utf-8'))['itemSpacing'], 16)
        self.assertNotIn('1:3', self.records())
        self.assets.clear()
        self.run_cli()
        self.assertEqual(self.batches, [['1:1', '1:3']])
        self.assertEqual(json.loads((self.root / '工作台/首页.json').read_text(encoding='utf-8')), self.screen)

    def test_limit_stops_requests_and_resume_keeps_completed_batches(self):
        self.limited = '1:2'
        self.assertIn('900 秒', self.run_cli('--batch-size', '1', status=1))
        self.assertEqual(self.batches, [['1:1'], ['1:2']])
        self.assertEqual(set(self.records()), {'1:1'})
        self.limited = None
        self.run_cli()
        self.assertEqual(self.batches, [['1:2', '2:4']])

    def test_conflicting_folders_invalid_names_and_unmanaged_files(self):
        self.first['children'] += [frame('1:3', '../A:B'), frame('1:4', 'A/B'), frame('1:5', 'a:b'),
                                   frame('1:6', '界' * 100), frame('1:7', 'CON')]
        self.second['name'] = '工作台'
        self.second['children'].append(node('SECTION', '2:5', '迭代', frame('2:6', '..')))
        (self.root / '工作台').mkdir(parents=True)
        original = self.root / '工作台/首页.png'
        original.write_bytes(b'personal file')
        (self.root / '工作台/任务列表.png').symlink_to(original)
        self.run_cli()
        self.assertEqual(original.read_bytes(), b'personal file')
        records = self.records()
        self.assertEqual(records['2:6']['png'], '工作台 [2-0]/迭代 [2-5]/未命名.png')
        self.assertEqual(records['1:7']['png'], '工作台/_CON.png')
        self.assertEqual(len({r['png'].casefold() for r in records.values()}), 9)
        for record in records.values():
            path = self.root / record['png']
            self.assertNotIn('..', path.relative_to(self.root).parts)
            self.assertEqual(path.read_bytes(), PNG)

    def test_scan_hundreds_of_screens_and_remove_stale_index_entries(self):
        self.first['children'] = [frame(f'3:{i}', f'任务 {i}') for i in range(244)]
        self.run_cli('--batch-size', '50')
        self.assertEqual([len(batch) for batch in self.batches], [50, 50, 50, 50, 45])
        self.assertEqual(len(self.records()), 245)
        self.first['children'].pop()
        self.run_cli()
        self.assertEqual(self.batches, [])
        self.assertNotIn('3:243', self.records())
        self.assertEqual((self.root / '工作台/任务 243.png').read_bytes(), PNG)
