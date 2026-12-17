#!/usr/bin/env python3
"""Retrieve and verify ART-015 event parts, then safely restore raw event files."""
import argparse, hashlib, pathlib, re, shutil, tempfile, urllib.request, zipfile, stat
ROOT = pathlib.Path(__file__).resolve().parents[1]
DEFAULT = 'https://tinkerbrief.com/wp-content/uploads/2026/12/'

def manifest(path):
    rows = {}
    for line in path.read_text().splitlines():
        digest, name = line.split('  ', 1)
        assert re.fullmatch(r'[0-9a-f]{64}', digest) and name not in rows
        rows[name] = digest
    return rows

def digest(path):
    with path.open('rb') as fp:
        return hashlib.file_digest(fp, 'sha256').hexdigest()

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--base-url', default=DEFAULT, help='HTTPS directory containing the published ZIP parts')
    parser.add_argument('--parts-dir', type=pathlib.Path, help='Use existing downloaded parts instead of retrieving them')
    args = parser.parse_args()
    chunks = manifest(ROOT/'distribution/SHA256SUMS.parts')
    expected = manifest(ROOT/'SHA256SUMS.events')
    if not args.parts_dir and not args.base_url.startswith('https://'):
        raise ValueError('HTTPS required')
    with tempfile.TemporaryDirectory(prefix='art015-events-') as tmp:
        staging = pathlib.Path(tmp)
        seen = set()
        for name, hash_ in chunks.items():
            if not re.fullmatch(r'ART-015-reader-events-part-\d{2}\.zip', name):
                raise ValueError(name)
            archive = args.parts_dir/name if args.parts_dir else staging/name
            if not args.parts_dir:
                with urllib.request.urlopen(args.base_url.rstrip('/')+'/'+name,timeout=120) as src, archive.open('wb') as dst:
                    shutil.copyfileobj(src,dst)
            if digest(archive) != hash_:
                raise ValueError(f'ZIP checksum mismatch: {name}')
            with zipfile.ZipFile(archive) as z:
                for info in z.infolist():
                    if info.is_dir(): continue
                    path = pathlib.PurePosixPath(info.filename)
                    if path.is_absolute() or '..' in path.parts or path.parts[0] != 'ART-015-reader-lab' or stat.S_ISLNK(info.external_attr>>16):
                        raise ValueError(f'Unsafe path: {path}')
                    rel = pathlib.PurePosixPath(*path.parts[1:]).as_posix()
                    if rel not in expected or rel in seen: raise ValueError(f'Unexpected/duplicate: {rel}')
                    seen.add(rel)
                    target = staging/'extracted'/rel
                    target.parent.mkdir(parents=True,exist_ok=True)
                    with z.open(info) as src,target.open('wb') as dst: shutil.copyfileobj(src,dst)
                    if digest(target) != expected[rel]: raise ValueError(f'Event checksum mismatch: {rel}')
        if seen != set(expected): raise ValueError('Incomplete event manifest')
        for rel in expected:
            target = ROOT/rel
            if not target.resolve().is_relative_to(ROOT): raise ValueError(f'Unsafe destination: {rel}')
            if target.exists() and (not target.is_file() or digest(target)!=expected[rel]): raise ValueError(f'Existing file differs: {rel}')
        for rel in expected:
            target = ROOT/rel
            if not target.exists():
                target.parent.mkdir(parents=True,exist_ok=True)
                shutil.copyfile(staging/'extracted'/rel,target)
        print(f'PASS: {len(chunks)} archives, {len(expected)} verified event files')

if __name__=='__main__': main()
