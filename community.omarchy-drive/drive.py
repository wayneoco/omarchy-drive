#!/usr/bin/python3
"""Drive transfer worker. Only this process writes mapping state."""
import fcntl
import json
import os
from pathlib import Path
import subprocess as sp
import sys
import time
import uuid

import accounts

BASE = Path.home() / '.local/state/omarchy-drive'
SCRIPT = str(Path(__file__).resolve())
MODES = ['Backup', 'Download', 'Two-way', 'Mirror']
SCHEDULES = {0: 'Manual only', 15: 'Every 15 minutes', 60: 'Hourly', 1440: 'Daily'}
ARCHIVE = 'Omarchy Drive Versions'


def load():
    try:
        data = json.loads((BASE / 'state.json').read_text())
    except FileNotFoundError:
        return {'jobs': [], 'history': [], 'account': None}
    data.setdefault('account', accounts.LEGACY)
    for job in data['jobs']:
        job.setdefault('account', accounts.LEGACY)
    return data


def save(data):
    tmp = BASE / 'state.tmp'
    tmp.write_text(json.dumps(data))
    tmp.replace(BASE / 'state.json')


def start(*args):
    sp.run(['systemd-run', '--user', '--collect', '--quiet', '--expand-environment=no', '--',
            '/usr/bin/python3', SCRIPT, *map(str, args)], check=True)


def notify(message):
    sp.run(['notify-send', 'Drive', message], check=False)


def check_path(local, remote, jobs, account):
    p = Path(local).resolve(strict=True)
    if not p.is_dir() or not p.is_relative_to(Path.home()) or p == Path.home() or p.relative_to(Path.home()).parts[0].startswith('.'):
        raise ValueError('Choose a non-hidden folder inside your home directory.')
    if not remote or any(x in ('', '.', '..') for x in remote.split('/')):
        raise ValueError('Choose a folder below the remote root.')
    if remote.split('/')[0].casefold() == ARCHIVE.casefold():
        raise ValueError('This Drive folder is reserved for version history.')
    for other in jobs:
        pairs = [(p, Path(other['local']))]
        if account['name'] == other['account']['name']:
            pairs.append((Path(remote.casefold()), Path(other['remote'].casefold())))
        for a, b in pairs:
            if a.is_relative_to(b) or b.is_relative_to(a):
                raise ValueError('A folder overlaps an existing mapping.')
    return str(p)


def identity(path):
    st = Path(path).stat()
    return [st.st_dev, st.st_ino]


def remote_path(job):
    return accounts.prefix(job['account']) + job['remote']


def versions(job):
    return str(BASE / 'versions' / job['id']), f"{accounts.prefix(job['account'])}{ARCHIVE}/{job['id']}"


def configure(job, patterns, keep):
    if not isinstance(patterns, list) or len(patterns) > 64 or any(
            not isinstance(p, str) or not p or len(p) > 256 or not p.isprintable()
            for p in patterns):
        raise ValueError('Use up to 64 patterns, each 1–256 printable characters.')
    if type(keep) is not bool:
        raise ValueError('Invalid version setting')
    updated = dict(job, exclude=patterns, versions=keep)
    if job['mode'] == 'Two-way' and job.get('exclude', []) != patterns and job['ready']:
        # Never compare a filtered tree against listings from another rule set.
        updated.update(ready=False, baseline=uuid.uuid4().hex)
    return updated


def sync_settings(job, mode, minutes):
    if mode not in MODES or type(minutes) is not int or minutes not in SCHEDULES:
        raise ValueError('Unknown sync mode or schedule.')
    if mode == 'Mirror' and minutes:
        raise ValueError('Mirrors require manual review.')
    updated = dict(job, mode=mode, minutes=minutes)
    if mode != job['mode']:
        # Old two-way listings must never be reused after a one-way interval.
        updated.pop('waiting', None)
        updated.pop('baseline', None)
        updated.update(ready=False, blocked=False)
        if mode == 'Two-way':
            updated['baseline'] = uuid.uuid4().hex
    return updated


def set_timer(enabled):
    action = 'enable' if enabled else 'disable'
    sp.run(['systemctl', '--user', action, '--now', 'omarchy-drive.timer'], check=True)


def initial_merge(job):
    return job['mode'] == 'Two-way' and (not job['ready'] or job.get('waiting', False))


def exclusions(job):
    return ['--exclude=' + pattern for pattern in job.get('exclude', [])]


def has_files(job, path):
    result = sp.run(['rclone', 'size', path, '--json', '--retries', '1', *exclusions(job)],
                    capture_output=True, check=True, timeout=120)
    count = json.loads(result.stdout)['count']
    if type(count) is not int or count < 0:
        raise ValueError('Invalid rclone file count')
    return count > 0


def prepare_merge(data, job, reviewed):
    # Only new mappings can wait. An empty established tree may mean deletions.
    try:
        local = has_files(job, job['local'])
        remote = has_files(job, remote_path(job))
    except (OSError, sp.SubprocessError, ValueError, KeyError, TypeError):
        reason = 'Cannot check both folders. Verify access and preview before retrying.'
    else:
        if not local and not remote:
            job.update(ready=True, waiting=True, failed=False, blocked=False, last=int(time.time()))
            save(data)
            return False
        if reviewed or not (local and remote):
            return True
        reason = 'Files appeared on both sides. Select the folder in Drive to preview the first merge.'
    job.update(failed=True, paused=True, last=int(time.time()))
    (BASE / (job['id'] + '.log')).write_text(reason + '\n')
    data['history'] = [[job['last'], Path(job['local']).name, False, job['id'], job['account']['name']], *data['history'][:29]]
    save(data)
    notify(reason)
    return False


def command(job, reviewed=False):
    local, remote = job['local'], remote_path(job)
    mode = job['mode']
    if mode == 'Two-way':
        work = BASE / job.get('baseline', job['id'])
        args = ['bisync', local, remote, '--workdir', str(work),
                '--max-delete', '10' if reviewed else '0',
                '--conflict-resolve', 'none', '--conflict-loser', 'num']
        if initial_merge(job):
            args += ['--resync-mode', 'newer']
    elif mode == 'Mirror':
        if not reviewed:
            raise ValueError('Mirror requires a reviewed preview')
        args = ['sync', local, remote, '--max-delete', '10']
    elif mode == 'Download':
        args = ['copy', remote, local]
    elif mode == 'Backup':
        args = ['copy', local, remote]
    else:
        raise ValueError('Unknown mode')
    args += exclusions(job)
    if job.get('versions'):
        if job['remote'].split('/')[0].casefold() == ARCHIVE.casefold():
            raise ValueError('Version history must be outside the mapping.')
        stamp = time.strftime('%Y%m%dT%H%M%SZ', time.gmtime()) + '-' + uuid.uuid4().hex[:8]
        here, there = (root + '/' + stamp for root in versions(job))
        if mode == 'Two-way':
            args += ['--backup-dir1', here, '--backup-dir2', there]
        else:
            args += ['--backup-dir', here if mode == 'Download' else there]
    return args


def run(data, job, args):
    title = Path(job['local']).name
    data['active'] = accounts.prefix(job['account']) + title
    data['active_id'] = job['id']
    save(data)
    log = BASE / (job['id'] + '.log')
    blocked = False
    with log.open('w') as out:
        proc = sp.Popen(['rclone', *args, '--stats', '2s', '--stats-one-line', '-v', '--retries', '1'],
                        stderr=sp.PIPE, stdout=sp.DEVNULL, text=True, errors='replace')
        for line in proc.stderr:
            if out.tell() > 2_000_000:
                out.seek(0)
                out.truncate()
            out.write(line)
            if 'Safety abort: too many deletes' in line:
                blocked = True
            if ' / ' in line and '%' in line:
                data['progress'] = line.strip()[-160:]
                save(data)
        proc.stderr.close()
        ok = proc.wait() == 0
    data.pop('active', None)
    data.pop('active_id', None)
    data.pop('progress', None)
    job['last'] = int(time.time())
    job['failed'] = not ok
    job['blocked'] = blocked and not ok
    if ok:
        job.pop('waiting', None)
        job['ready'] = True
    else:
        job['paused'] = True
    data['history'] = [[job['last'], title, ok, job['id'], job['account']['name']], *data['history'][:29]]
    save(data)
    if job['blocked']:
        notify('Deletion blocked. Select the folder in Drive → Preview & run to review.')
    else:
        notify('Transfer complete' if ok else 'Transfer failed. Check Activity before retrying.')


def worker(action, *args):
    BASE.mkdir(parents=True, exist_ok=True)
    with (BASE / 'lock').open('w') as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            if action != 'due':
                notify('Drive is busy. Try again after the current transfer.')
            return
        data = load()
        jobs = data['jobs']
        if data.pop('active', None):
            data.pop('progress', None)
            active_id = data.pop('active_id', None)
            for j in jobs:
                if j['id'] == active_id:
                    j.update(paused=True, failed=True)
            save(data)
            notify('Interrupted transfer. Review the affected folder before retrying.')
            return
        if action == 'init':
            if not data['account']:
                data['account'] = accounts.default(accounts.configured())
            save(data)
            return
        if action == 'switch':
            account = json.loads(args[0])
            if account not in accounts.configured() and not any(j['account'] == account for j in jobs):
                raise ValueError('Unknown remote')
            data['account'] = account
            save(data)
            return
        if action not in ('once', 'add', 'pause', 'resume', 'remove', 'run', 'settings', 'due', 'all'):
            raise ValueError('Unknown action')
        if action == 'once':
            direction, local, remote, selected = args
            account = json.loads(selected)
            src, dst = local, accounts.require(account) + remote
            if direction == 'Download':
                src, dst = dst, src
            run(data, {'id': 'manual', 'local': local, 'account': account}, ['copy', src, dst, '--ignore-existing'])
            return
        reviewed = action in ('add', 'run', 'settings')
        if action in ('run', 'settings'):
            original, *changes = json.loads(args[0])
            current = next((j for j in jobs if j['id'] == original['id']), None)
            if not current or original != current:
                notify('Mapping changed. Open a fresh preview.')
                return
            if action == 'settings':
                updated = sync_settings(current, *changes)
                if updated['minutes'] and not current['minutes']:
                    set_timer(True)
                current.update(updated)
                save(data)
                if original['minutes'] and not any(j['minutes'] for j in jobs):
                    set_timer(False)
                if current['mode'] == original['mode']:
                    notify('Sync schedule saved.')
                    return
            else:
                current.update(configure(current, *changes))
            action, args = 'run', [current['id']]
        if action == 'add':
            job = json.loads(args[0])
            job = configure(job, job.get('exclude', []), job.get('versions', False))
            accounts.require(job['account'])
            job['local'] = check_path(job['local'], job['remote'], jobs, job['account'])
            if identity(job['local']) != job['identity']:
                raise ValueError('Folder changed')
            jobs.append(job)
            save(data)
            action, args = 'run', [job['id']]
        if action in ('pause', 'resume', 'remove'):
            j = next(j for j in jobs if j['id'] == args[0])
            if action == 'remove':
                jobs.remove(j)
            else:
                if action == 'resume' and j.get('failed'):
                    notify('Preview and run successfully before resuming.')
                    return
                j['paused'] = action == 'pause'
            save(data)
            if action == 'remove' and not any(job['minutes'] for job in jobs):
                set_timer(False)
            return
        selected = json.loads(args[0]) if action == 'all' and args else data['account']
        for j in jobs:
            if action == 'all' and j['account'] != selected:
                continue
            if action == 'run' and j['id'] != args[0]:
                continue
            if action != 'run' and (j['paused'] or not j['ready'] or j['mode'] == 'Mirror'):
                continue
            if action == 'due' and (not j['minutes'] or time.time() - j['last'] < j['minutes'] * 60):
                continue
            try:
                if identity(j['local']) != j['identity'] or str(Path(j['local']).resolve()) != j['local']:
                    raise ValueError('Folder changed')
            except (OSError, ValueError):
                j.update(paused=True, failed=True)
                save(data)
                notify('Local folder missing or replaced. Mapping paused.')
                continue
            try:
                accounts.require(j['account'])
            except (ValueError, OSError, sp.SubprocessError):
                j.update(paused=True, failed=True)
                save(data)
                notify('Cannot verify the configured remote. Mapping paused.')
                continue
            if initial_merge(j) and not prepare_merge(data, j, reviewed):
                continue
            run(data, j, command(j, reviewed))


if __name__ == '__main__':
    os.umask(0o077)
    try:
        worker(*sys.argv[1:])
    except Exception:
        notify('Drive operation stopped. Check the user journal.')
        raise
