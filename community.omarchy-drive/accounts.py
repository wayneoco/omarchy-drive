"""Use named rclone remotes without reading credentials or accepting inline backends."""
import json
import subprocess as sp
import sys

# Older installations only supported this exact remote. Never infer a replacement.
LEGACY = {'name': 'gdrive', 'type': 'drive'}


def configured():
    raw = sp.check_output(['rclone', 'listremotes', '--json'], timeout=10)
    remotes = []
    for entry in json.loads(raw):
        name = entry['name']
        if (name and name.isprintable() and not name.startswith('-')
                and not any(c in name for c in ':,\\/')):
            remotes.append({'name': name, 'type': entry['type']})
    return remotes


def default(remotes):
    if LEGACY in remotes:
        return LEGACY
    return next((r for r in remotes if r['type'] == 'drive'), None)


def prefix(account):
    return account['name'] + ':'


def require(account):
    if not account or account not in configured():
        raise ValueError('Remote missing or changed. Check rclone or choose another remote in Drive.')
    return prefix(account)


def quota(account):
    remote = require(account)
    result = sp.run(['rclone', 'about', remote, '--json', '--retries', '1', '--low-level-retries', '2'],
                    capture_output=True, timeout=15)
    if result.returncode:
        # Not all backends implement about. Lack of quota is not a connectivity test.
        return {'unavailable': True}
    data = json.loads(result.stdout)
    return {key: data[key] for key in ('total', 'free') if type(data.get(key)) is int and data[key] >= 0}


if __name__ == '__main__':
    try:
        print(json.dumps(quota(json.loads(sys.argv[1]))))
    except (ValueError, OSError, sp.SubprocessError):
        print(json.dumps({'unavailable': True}))
