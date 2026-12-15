#!/usr/bin/env python3
"""Export the workspace's design frames as version-matched PNG and Figma node JSON."""

import argparse
import getpass
import gzip
import hashlib
import json
import os
import re
import sys
import tempfile
import time
import unicodedata
from contextlib import contextmanager
from http.client import HTTPException
from pathlib import Path
from urllib.error import HTTPError
from urllib.parse import urlencode, urlsplit
from urllib.request import Request, urlopen


FILE_KEY = 'eJoWX5d59qC3rsfjytl9Qd'


class ExportError(Exception):
    pass


class RateLimit(ExportError):
    pass


def request(req):
    for attempt in range(2):
        try:
            return urlopen(req, timeout=120)
        except HTTPError as exc:
            exc.close()
            if exc.code == 429:
                delay = exc.headers.get('Retry-After', '')
                if not attempt and delay.isdecimal() and int(delay) <= 60:
                    time.sleep(int(delay))
                    continue
                wait = f'{delay} 秒后' if delay.isdecimal() else '稍后'
                raise RateLimit(f'HTTP 429：达到读取限制，请在{wait}重跑以续传。') from None
            hint = ''
            if exc.code in (401, 403, 404):
                hint = '，请核对文件权限、令牌有效期及 file_content:read'
            elif exc.code in (400, 500):
                hint = '，文件过大可用 --by-page，渲染超时可减小 --batch-size'
            raise ExportError(f'HTTP {exc.code}{hint}') from None
        except (OSError, HTTPException, ValueError) as exc:
            # A CDN URL may contain a signed query. Never log it, or request headers.
            raise ExportError(f'网络请求失败：{type(exc).__name__}') from None


class Figma:
    def __init__(self, key, token):
        self.key = key
        self.token = token

    def get(self, resource, **params):
        req = Request(f'https://api.figma.com/v1/{resource}/{self.key}?{urlencode(params)}')
        req.add_unredirected_header('X-Figma-Token', self.token)
        req.add_header('Accept-Encoding', 'gzip')
        with request(req) as response:
            if response.headers.get('Content-Encoding') == 'gzip':
                with gzip.GzipFile(fileobj=response) as decoded:
                    return json.load(decoded)
            return json.load(response)


@contextmanager
def atomic_file(path):
    tmp = tempfile.NamedTemporaryFile(dir=path.parent, delete=False)
    try:
        with tmp:
            yield tmp
        os.replace(tmp.name, path)
    finally:
        Path(tmp.name).unlink(missing_ok=True)


def download(url, path):
    if not url or urlsplit(url).scheme != 'https':
        raise ExportError('未获得可用的 PNG 地址，请检查画板可见性。')
    digest = hashlib.sha256()
    # Signed asset URLs are fetched without the Figma credential.
    with request(Request(url)) as response, atomic_file(path) as tmp:
        for chunk in iter(lambda: response.read(256 * 1024), b''):
            tmp.write(chunk)
            digest.update(chunk)
        if tmp.tell() < 45:
            raise ExportError('图片内容不完整。')
        tmp.seek(0)
        if tmp.read(16) != b'\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR':
            raise ExportError('下载结果不是 PNG。')
        tmp.seek(-12, os.SEEK_END)
        if tmp.read() != b'\x00\x00\x00\x00IEND\xaeB`\x82':
            raise ExportError('PNG 下载不完整。')
    return digest.hexdigest()


def frames(node, scope, screens_only, parents=()):
    """Only the outer frame is a screen; keep nested controls in its JSON."""
    if not node.get('visible', True) or node.get('opacity') == 0:
        return
    kind = node['type']
    selected = node['id'] == scope
    if selected:
        scope = None
    if kind in ('CANVAS', 'SECTION'):
        parents = (*parents, node)
    if kind == 'FRAME' and scope is None:
        bounds = node.get('absoluteBoundingBox') or {}
        if selected or not screens_only or (bounds.get('width', 0) >= 1000 and bounds.get('height', 0) >= 600):
            yield parents, node
        return
    # GET file?ids=... may also return unrelated canvases and component dependencies.
    if scope is not None or kind in ('DOCUMENT', 'CANVAS', 'SECTION', 'GROUP'):
        for child in node.get('children', ()):
            yield from frames(child, scope, screens_only, parents)


def by_page(api, index, screens_only):
    for page in index['document']['children']:
        if page['type'] == 'CANVAS' and page.get('visible', True):
            tree = api.get('files', ids=page['id'], version=index['version'], geometry='paths')
            yield from frames(tree['document'], page['id'], screens_only)
            del tree


def safe_name(value):
    name = re.sub(r'[\x00-\x1f<>:"/\\|?*]', '_', unicodedata.normalize('NFC', value))
    name = name.encode()[:160].decode(errors='ignore').strip(' .') or '未命名'
    if re.fullmatch(r'CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9]', name.split('.')[0], re.I):
        name = '_' + name
    return name


class Archive:
    def __init__(self, root, key):
        self.root = root.resolve()
        self.root.mkdir(parents=True, exist_ok=True, mode=0o700)
        self.index = self.root / 'manifest.json'
        self.data = {'fileKey': key, 'folders': {}, 'frames': {}}
        if self.index.is_symlink():
            raise ExportError('拒绝使用符号链接形式的清单。')
        if self.index.exists():
            self.data = json.loads(self.index.read_text(encoding='utf-8'))
            if self.data.get('fileKey') != key:
                raise ExportError('目录已有其他文件的清单，请指定不同的 --output。')
        # Reserve existing names by node ID even during a partial export or after reordering.
        self.directories = {}
        self.used = {'manifest.json': ''}
        for name, owner in self.data['folders'].items():
            self.used[name.casefold()] = owner
        for owner, record in self.data['frames'].items():
            for ext in ('png', 'json'):
                self.used[record[ext].casefold()] = owner

    def available(self, name, owner, folder):
        path = self.root / name
        if path.is_symlink():
            return False
        known = self.used.get(name.casefold())
        if known is not None and known != owner:
            return False
        if not path.exists():
            return True
        return path.is_dir() if folder else known == owner and path.is_file()

    def allocate(self, directory, node, extensions):
        label = safe_name(node['name'])
        suffix = safe_name(node['id'].replace(':', '-'))
        stem = label
        attempt = 0
        while True:
            names = [(directory / (stem + ext)).as_posix() for ext in extensions]
            if all(self.available(name, node['id'], extensions == ('',)) for name in names):
                for name in names:
                    self.used[name.casefold()] = node['id']
                return names
            attempt += 1
            tag = suffix if attempt == 1 else f'{suffix}-{attempt}'
            stem = f'{label} [{tag}]'

    def paths(self, parents, frame):
        directory = Path()
        for parent in parents:
            owner = parent['id']
            if owner not in self.directories:
                name, = self.allocate(directory, parent, ('',))
                (self.root / name).mkdir(exist_ok=True, mode=0o700)
                self.data['folders'][name] = owner
                self.directories[owner] = Path(name)
            directory = self.directories[owner]
        return self.allocate(directory, frame, ('.png', '.json'))

    def save(self):
        with atomic_file(self.index) as out:
            out.write(json.dumps(self.data, ensure_ascii=False, indent=2).encode())


def matches(path, digest):
    if not path.is_file():
        return False
    actual = hashlib.sha256()
    with path.open('rb') as src:
        for chunk in iter(lambda: src.read(256 * 1024), b''):
            actual.update(chunk)
    return actual.hexdigest() == digest


def render_batch(api, archive, version, scale, batch):
    reply = api.get('images', ids=','.join(batch), version=version, format='png',
                    scale=scale, contents_only='true', use_absolute_bounds='true')
    images = reply.get('images')
    if not isinstance(images, dict):
        raise ExportError('Figma 未返回渲染清单。')
    failed = 0
    try:
        for node_id, (record, layers) in batch.items():
            try:
                digest = download(images.get(node_id), archive.root / record['png'])
            except RateLimit:
                raise
            except (ExportError, HTTPException, OSError) as exc:
                failed += 1
                print(f"失败 {node_id} {record['png']}：{exc}", file=sys.stderr)
                continue
            with atomic_file(archive.root / record['json']) as out:
                out.write(layers)
            archive.data['frames'][node_id] = dict(record, version=version, pngSha256=digest)
            print(f"已导出 {record['png']}", flush=True)
    finally:
        archive.save()
    return failed


def export(api, options):
    archive = Archive(options.output, api.key)
    params = {'depth': 1} if options.by_page else {'geometry': 'paths'}
    if options.node_id:
        params['ids'] = options.node_id
    source = api.get('files', **params)
    version = source.get('version')
    if not version or not source.get('document'):
        raise ExportError('缺少 Figma 文件版本或图层数据。')
    screens = (by_page(api, source, options.screens_only) if options.by_page
               else frames(source['document'], options.node_id, options.screens_only))
    batch = {}
    current = set()
    skipped = failed = 0
    for parents, node in screens:
        node_id = node['id']
        current.add(node_id)
        png, layers_path = archive.paths(parents, node)
        layers = json.dumps(node, sort_keys=True, ensure_ascii=False, separators=(',', ':')).encode()
        fingerprint = hashlib.sha256(layers).hexdigest()
        previous = archive.data['frames'].get(node_id)
        if (not options.force and previous and previous['png'] == png and previous['scale'] == options.scale
                and previous['jsonSha256'] == fingerprint and matches(archive.root / png, previous['pngSha256'])):
            if not matches(archive.root / layers_path, fingerprint):
                with atomic_file(archive.root / layers_path) as out:
                    out.write(layers)
            skipped += 1
            continue
        record = {'name': node['name'], 'page': parents[0]['name'], 'sections': [p['name'] for p in parents[1:]],
                  'png': png, 'json': layers_path, 'jsonSha256': fingerprint, 'scale': options.scale}
        batch[node_id] = record, layers
        if len(batch) == options.batch_size:
            failed += render_batch(api, archive, version, options.scale, batch)
            batch.clear()
    total = len(current)
    if not total:
        raise ExportError('未找到可见画板。请核对节点 ID、图层可见性或尺寸筛选。')
    if batch:
        failed += render_batch(api, archive, version, options.scale, batch)
    if not failed and not options.node_id and not options.screens_only:
        # A complete scan can retire deleted frames from the index, never delete local files.
        retired = archive.data['frames'].keys() - current
        if retired:
            for node_id in retired:
                del archive.data['frames'][node_id]
            archive.save()
    print(f'共 {total} 张，导出 {total - skipped - failed}，复用 {skipped}，失败 {failed}。目录：{archive.root}')
    return int(failed != 0)


def main():
    parser = argparse.ArgumentParser(description='只读导出 Figma 画板及完整图层。默认导出《我的工作台》所有页面。')
    parser.add_argument('--file-key', default=FILE_KEY, help='Figma 文件 Key，不含 URL')
    scope = parser.add_mutually_exclusive_group()
    scope.add_argument('--node-id', help='仅导出指定 Page、Section 或 Frame，例如 27:18399')
    scope.add_argument('--by-page', action='store_true', help='大文件按 Page 分批读取，降低内存占用，增加请求数')
    parser.add_argument('--output', type=Path, default=Path('figma-export'), help='输出目录（默认 figma-export）')
    parser.add_argument('--scale', type=float, default=1.0, help='PNG 倍率，0.01 至 4（默认 1）')
    parser.add_argument('--batch-size', type=int, default=50, help='每批渲染画板数，1 至 100（默认 50）')
    parser.add_argument('--screens-only', action='store_true', help='仅选宽 ≥ 1000 且高 ≥ 600 的画板（直接指定 Frame 除外）')
    parser.add_argument('--force', action='store_true', help='忽略缓存，重新渲染选定范围')
    options = parser.parse_args()
    if not re.fullmatch(r'[A-Za-z0-9_-]+', options.file_key):
        parser.error('请提供文件 Key，不是链接。')
    if options.node_id is not None:
        options.node_id = options.node_id.replace('-', ':')
        if not re.fullmatch(r'[0-9]+:[0-9]+', options.node_id):
            parser.error('节点 ID 应为 27:18399 或 27-18399 这样的格式。')
    if not 0.01 <= options.scale <= 4 or not 1 <= options.batch_size <= 100:
        parser.error('倍率应为 0.01 至 4，每批 1 至 100 张。')
    token = os.environ.get('FIGMA_TOKEN', '').strip()
    if not token and sys.stdin.isatty():
        token = getpass.getpass('Figma 个人访问令牌（输入不回显）：').strip()
    if not token or not token.isascii() or not token.isprintable():
        parser.error('请在本地终端输入令牌，或设置 FIGMA_TOKEN（仅需 file_content:read）。')
    try:
        return export(Figma(options.file_key, token), options)
    except (ExportError, OSError, HTTPException, EOFError, ValueError, KeyError) as exc:
        print(f'导出停止：{exc}', file=sys.stderr)
        return 1


if __name__ == '__main__':
    sys.exit(main())
