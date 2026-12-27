#!/usr/bin/python3
import fcntl
import json
import os
from pathlib import Path
import subprocess as sp
import sys
import time
import uuid

import gi
gi.require_version('Gtk', '3.0')
from gi.repository import Gtk, GLib, Pango
import accounts
import drive as d
from dialogs import (BACK, Back, accepted, add_back, ask, dialog, hint, label,
                     message, review, scrolled, style, styled)


def steps(*pages):
    """Revisit one page at a time. Invalidate later answers if an earlier one changes."""
    answers = [None] * len(pages)
    index = 0
    while index < len(pages):
        try:
            value = pages[index](*answers[:index], previous=answers[index])
        except Back:
            if not index:
                raise
            index -= 1
            continue
        if value != answers[index]:
            answers[index + 1:] = [None] * (len(pages) - index - 1)
        answers[index] = value
        index += 1
    return answers[-1]


def fetch(args, limit=2000000, *, browser=None):
    win = browser
    if win is None:
        win = dialog('Preparing preview…', ['Cancel'], width=390, back=True)
        win.get_content_area().add(Gtk.Spinner(active=True, height_request=26))
    p = sp.Popen(['rclone', *args, '--retries', '1', '--low-level-retries', '2'],
                 stdout=sp.PIPE, stderr=sp.STDOUT)
    os.set_blocking(p.stdout.fileno(), False)
    buf = bytearray()
    def tick():
        buf.extend(p.stdout.read(65536) or b'')
        if len(buf) > limit or p.poll() is not None:
            buf.extend(p.stdout.read(65536) or b'')
            win.response(Gtk.ResponseType.APPLY)
            return False
        return True
    timer = GLib.timeout_add(40, tick)
    if browser is None:
        win.show_all()
    response = win.run()
    if browser is None:
        win.destroy()
    if response != Gtk.ResponseType.APPLY:
        GLib.source_remove(timer)
        p.kill()
        p.wait()
        if response == BACK:
            raise Back
        raise SystemExit
    if len(buf) > limit:
        p.kill()
        p.wait()
        raise ValueError('Too many results. Choose a smaller folder.')
    result = buf.decode(errors='replace')
    if p.returncode:
        if 'Safety abort:' in result:
            raise ValueError('Rclone blocked this preview: too many deletions or every file changed. '
                             'Check both folders and restore any missing files before retrying. No transfer started.')
        raise ValueError(result[-1800:])
    return result


def local(file=False, previous=None):
    style()
    mode = Gtk.FileChooserAction.OPEN if file else Gtk.FileChooserAction.SELECT_FOLDER
    win = Gtk.FileChooserDialog(title='Select local file' if file else 'Select local folder', action=mode)
    add_back(win)
    win.add_buttons('Cancel', 1, 'Select', 2)
    styled(win.get_widget_for_response(2), 'suggested-action')
    win.set_default_size(820, 540)
    if previous and file:
        win.set_filename(previous)
    else:
        win.set_current_folder(previous or str(Path.home()))
    response = win.run()
    name = win.get_filename()
    win.destroy()
    accepted(response)
    if not name:
        raise SystemExit
    return name


def populate(store, entries):
    for entry in sorted(entries, key=lambda x: (not x['IsDir'], x['Name'].casefold())):
        name = entry['Name']
        if name in ('', '.', '..') or '/' in name or len(name) > 512:
            continue
        folder = entry['IsDir']
        size = entry.get('Size', -1)
        size_text = '' if folder or size < 0 else GLib.format_size(size)
        store.append(['folder-symbolic' if folder else 'text-x-generic-symbolic', name, folder, size_text])


def browser_window(files, remote, previous=None):
    win = dialog('Browse Drive' if files else 'Choose a Drive folder',
                 ['Cancel', 'Download' if files else 'Use this folder'], width=680, back=not files)
    box = win.get_content_area()
    nav = Gtk.Box(spacing=10)
    up = Gtk.Button.new_from_icon_name('go-up-symbolic', Gtk.IconSize.BUTTON)
    up.set_tooltip_text('Parent folder')
    up.connect('clicked', lambda *_: win.response(3))
    nav.add(up)
    location = label('', 'section', ellipsize=Pango.EllipsizeMode.START, hexpand=True, max_width_chars=38)
    nav.add(location)
    create = Gtk.Button(label='+  New folder')
    create.connect('clicked', lambda *_: win.response(4))
    nav.add(create)
    box.add(nav)
    search = Gtk.SearchEntry()
    search.set_placeholder_text('Search this folder')
    box.add(search)
    store = Gtk.ListStore(str, str, bool, str)
    model = store.filter_new()
    model.set_visible_func(lambda m, it, _: search.get_text().casefold() in m[it][1].casefold())
    tree = Gtk.TreeView(model=model, headers_visible=False, enable_search=False)
    tree.append_column(Gtk.TreeViewColumn('', Gtk.CellRendererPixbuf(xpad=8, ypad=8), icon_name=0))
    filename = Gtk.CellRendererText(ellipsize=Pango.EllipsizeMode.MIDDLE, ypad=9)
    column = Gtk.TreeViewColumn('Name', filename, text=1)
    column.set_expand(True)
    tree.append_column(column)
    tree.append_column(Gtk.TreeViewColumn('Size', Gtk.CellRendererText(xalign=1, xpad=12), text=3))
    tree.connect('row-activated', lambda *_: win.response(5))
    selection = tree.get_selection()
    primary = win.get_widget_for_response(2)
    if files:
        primary.set_sensitive(False)
        selection.connect('changed', lambda s: primary.set_sensitive(s.count_selected_rows() > 0))
    stack = Gtk.Stack()
    stack.add_named(scrolled(tree, 300), 'list')
    empty = label('', 'secondary', halign=Gtk.Align.CENTER)
    stack.add_named(empty, 'empty')
    loading = Gtk.Box(spacing=10, halign=Gtk.Align.CENTER, valign=Gtk.Align.CENTER)
    spinner = Gtk.Spinner()
    loading.add(spinner)
    loading.add(label('Loading folder…', 'secondary'))
    stack.add_named(loading, 'loading')
    box.add(stack)
    def filter_rows(*_):
        selection.unselect_all()
        model.refilter()
        empty.set_text('No matches' if search.get_text() else 'No files or folders' if files else 'No subfolders')
        stack.set_visible_child_name('list' if len(model) else 'empty')
    search.connect('changed', filter_rows)
    box.add(hint('Double-click a folder to open it. Select a file or folder to download.' if files else
                 'Double-click to enter a folder, then choose Use this folder.'))
    def choose(path, create_folder):
        nonlocal previous
        location.set_text(remote + (' / ' + path.replace('/', ' / ') if path else ''))
        location.set_tooltip_text(location.get_text())
        nav.set_sensitive(False)
        search.set_sensitive(False)
        store.clear()
        search.set_text('')
        primary.set_sensitive(False)
        stack.set_visible_child_name('loading')
        spinner.start()
        if create_folder:
            fetch(['mkdir', remote + path], browser=win)
        args = ['lsjson', remote + path, '--no-modtime', '--no-mimetype']
        if not files:
            args.append('--dirs-only')
        populate(store, json.loads(fetch(args, browser=win)))
        spinner.stop()
        filter_rows()
        up.set_sensitive(bool(path))
        nav.set_sensitive(True)
        search.set_sensitive(True)
        primary.set_sensitive(not files)
        search.grab_focus()
        if files and previous:
            for row in model:
                if row[1] == previous[0].rpartition('/')[2] and row[2] == previous[1]:
                    selection.select_path(row.path)
                    tree.scroll_to_cell(row.path)
                    break
            previous = None
        response = win.run()
        _, it = selection.get_selected()
        return response, tuple(model[it]) if it is not None else None

    win.show_all()
    return win, choose


def browse(remote, files=False, previous=None):
    win, choose = browser_window(files, remote, previous)
    try:
        path = previous[0].rpartition('/')[0] if files and previous else previous or ''
        return navigate(win, choose, files, remote, path)
    finally:
        win.destroy()


def navigate(win, choose, files, remote, path):
    create_folder = False
    while True:
        r, row = choose(path, create_folder)
        create_folder = False
        if r == BACK:
            raise Back
        if r <= 1:
            raise SystemExit
        if r == 3:
            path = path.rpartition('/')[0]
        elif r == 4:
            popup = dialog('Create Drive folder', ['Cancel', 'Create'], back=True)
            popup.set_transient_for(win)
            name = Gtk.Entry(max_length=150, placeholder_text='Folder name')
            popup.get_content_area().add(hint(remote + path))
            popup.get_content_area().add(name)
            popup.show_all()
            answer = popup.run()
            part = name.get_text().strip()
            popup.destroy()
            if answer == 2 and part not in ('', '.', '..') and '/' not in part:
                path = '/'.join(filter(None, [path, part]))
                create_folder = True
        elif r == 2 and not files:
            return path
        elif row:
            child = '/'.join(filter(None, [path, row[1]]))
            if row[2] and r == 5:
                path = child
            elif files:
                return child, row[2]


def select(title, values, previous=None):
    win = dialog(title, ['Cancel', 'Continue'], 'folder-symbolic', 480)
    combo = Gtk.ComboBoxText()
    for value in values:
        combo.append_text(value)
    combo.set_active(previous or 0)
    win.get_content_area().add(combo)
    win.show_all()
    response = win.run()
    result = combo.get_active()
    win.destroy()
    if response != 2:
        raise SystemExit
    return result


def sync_dialog(job=None, previous=None):
    title = 'Edit sync' if job else 'Add a synced folder'
    win = dialog(title, ['Cancel', 'Continue'], 'view-refresh-symbolic' if job else 'folder-new-symbolic', 500, back=bool(job))
    box = win.get_content_area()
    if job:
        box.add(hint(f"{job['local']}\n{d.remote_path(job)}"))
    mode = Gtk.ComboBoxText()
    for name in d.MODES:
        mode.append(name, name)
    initial = previous or ((job['mode'], job['minutes']) if job else ('Backup', 0))
    mode.set_active_id(initial[0])
    schedule = Gtk.ComboBoxText()
    for minutes, text in d.SCHEDULES.items():
        schedule.append(str(minutes), text)
    schedule.set_active_id(str(initial[1]))
    box.add(label('Sync mode', 'section'))
    box.add(mode)
    box.add(label('Schedule', 'section'))
    box.add(schedule)
    summary = hint('')
    # Reserve room for the longest mode description so controls stay put.
    summary.set_yalign(0)
    summary.set_size_request(-1, summary.create_pango_layout('Ag').get_pixel_size()[1] * 5)
    box.add(summary)
    primary = win.get_widget_for_response(2)
    saved_interval = schedule.get_active_id()

    def describe(*_):
        nonlocal saved_interval
        selected = mode.get_active_id()
        if selected == 'Mirror' and schedule.get_sensitive():
            saved_interval = schedule.get_active_id()
            schedule.set_sensitive(False)
            schedule.set_active_id('0')
        elif selected != 'Mirror' and not schedule.get_sensitive():
            schedule.set_sensitive(True)
            schedule.set_active_id(saved_interval)
        explanation = {
            'Backup': 'Local → remote. Update changed files and keep extra remote files.',
            'Download': 'Remote → local. Update changed files and keep extra local files.',
            'Two-way': 'Merge both folders. Deletions require review before they propagate.',
            'Mirror': 'Local → remote. Extra remote files will be deleted. Manual runs only.',
        }[selected]
        if job and selected == job['mode']:
            primary.set_label('Save schedule')
            primary.set_sensitive(int(schedule.get_active_id()) != job['minutes'])
            explanation += ' Saving the schedule does not start a transfer.'
        else:
            primary.set_label('Preview changes' if job else 'Continue')
            primary.set_sensitive(True)
            explanation += ' The first run starts after you approve the preview.'
        if job and job['paused']:
            explanation += ' This mapping will stay paused.'
        summary.set_text(explanation)

    mode.connect('changed', describe)
    schedule.connect('changed', describe)
    describe()
    win.show_all()
    response = win.run()
    result = mode.get_active_id(), int(schedule.get_active_id())
    win.destroy()
    accepted(response)
    return result


def protections(job, new=False, previous=None):
    win = dialog('Folder protections', ['Cancel', 'Preview changes'], 'security-high-symbolic', 630, back=True)
    draft = previous or job
    box = win.get_content_area()
    box.add(label('Excluded files and folders', 'section'))
    box.add(hint('One rclone pattern per line, relative to the mapped folder.\nExamples:  .git/**    *.tmp    /.obsidian/workspace*.json'))
    editor = Gtk.TextView(monospace=True, left_margin=12, right_margin=12, top_margin=10, bottom_margin=10)
    buf = editor.get_buffer()
    buf.set_text('\n'.join(draft.get('exclude', [])))
    box.add(scrolled(editor, 100))
    row = Gtk.Box(spacing=10)
    row.add(label('Version history', 'section', hexpand=True))
    keep = Gtk.Switch(active=draft.get('versions', new))
    row.add(keep)
    box.add(row)
    box.add(hint('Keep replaced and deleted destination files on the same side. Versions use storage and never expire automatically.'))
    paths = Gtk.Expander(label='Version locations')
    locations = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=6)
    paths.add(locations)
    box.add(paths)
    here, there = d.versions(job)
    if job['mode'] in ('Two-way', 'Download'):
        locations.add(label(here, 'secondary', selectable=True, wrap=True, wrap_mode=Pango.WrapMode.CHAR, max_width_chars=60))
    if job['mode'] != 'Download':
        locations.add(label(there, 'secondary', selectable=True, wrap=True, wrap_mode=Pango.WrapMode.CHAR, max_width_chars=60))
    if job['mode'] == 'Two-way':
        box.add(label('Automatic runs stop for deletions. Reviewed runs retain the 10% limit. Changing exclusions starts a fresh merge and can restore deleted files.', 'notice', wrap=True, max_width_chars=58))
    win.show_all()
    response = win.run()
    lines = buf.get_text(*buf.get_bounds(), True).splitlines()
    patterns = list(dict.fromkeys(line.strip() for line in lines if line.strip()))
    enabled = keep.get_active()
    win.destroy()
    accepted(response)
    return d.configure(job, patterns, enabled)


def protected_preview(job, new=False):
    return steps(
        lambda previous: protections(job, new, previous),
        lambda draft, previous: preview(job, new=new, draft=draft),
    )


def preview(job, new=False, draft=None, settings=None):
    original = job
    accounts.require(job['account'])
    if settings:
        job = d.sync_settings(job, *settings)
    elif draft is not None:
        job = draft
    mode = job['mode']
    warning = {
        'Backup': 'Local → Drive. Replaces changed files, never deletes extras.',
        'Download': 'Drive → local. Replaces changed files, never deletes extras.',
        'Two-way': ('Reviewed run: deletions can propagate BOTH ways (10% limit). Conflicts keep numbered copies.' if not d.initial_merge(job) else 'Fresh merge: newer files win collisions. Files missing on one side can reappear. Keep an independent backup.'),
        'Mirror': 'Local → Drive. DELETES extra Drive files. Manual only.'
    }[mode]
    with (d.BASE / 'lock').open('w') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        if d.identity(job['local']) != job['identity']:
            raise ValueError('Local folder replaced. Remove the mapping and create a new one.')
        result = fetch([*d.command(job, reviewed=True), '--dry-run', '--color', 'NEVER', '-v'], 58000)
    rules = ', '.join(job.get('exclude', [])) or 'None'
    history = 'On' if job.get('versions') else 'Off'
    text = (f"Local       {job['local']}\nRemote      {d.remote_path(job)}\n"
            f"Schedule    {d.SCHEDULES[job['minutes']]}\nVersions    {history}\nExcluded    {rules}\n\n{result}")
    if settings:
        text = f"Mode        {original['mode']} → {mode}\n" + text
    if len(text) > 64000:
        raise ValueError('Preview too large to review. Choose a smaller folder.')
    editing = not new and (draft is not None or settings is not None)
    if review(mode, warning, text, 'Apply & run' if editing else 'Start transfer'):
        if settings:
            d.start('settings', json.dumps([original, *settings]))
        elif new:
            if job['minutes']:
                d.set_timer(True)
            d.start('add', json.dumps(job))
        else:
            d.start('run', json.dumps([original, job.get('exclude', []), job.get('versions', False)]))


def folder_dialog(job, *, back=False):
    win = dialog(Path(job['local']).name, ['Close', 'Preview & run'], 'folder-symbolic', back=back)
    box = win.get_content_area()
    cadence = {0: 'Manual', 60: 'Hourly', 1440: 'Daily'}.get(job['minutes'], f"Every {job['minutes']} min")
    grid = styled(Gtk.Grid(column_spacing=22, row_spacing=14), 'details')
    box.add(grid)
    status = 'Paused' if job['paused'] else 'Waiting for files' if job.get('waiting') else 'Enabled'
    if job.get('failed'):
        status = 'Review deletions' if job.get('blocked') else 'Needs attention'
    rows = [('Local folder', job['local']), ('Remote', d.remote_path(job)),
            ('Sync', f"{job['mode']}  ·  {cadence}"), ('Status', status),
            ('Version history', 'On' if job.get('versions') else 'Off'),
            ('Exclusions', ', '.join(job.get('exclude', [])) or 'None')]
    for row, (label, value) in enumerate(rows):
        key = Gtk.Label(label=label, xalign=0, yalign=0)
        key.get_style_context().add_class('dim-label')
        grid.attach(key, 0, row, 1, 1)
        grid.attach(Gtk.Label(label=value, xalign=0, selectable=True, max_width_chars=38,
                              ellipsize=Pango.EllipsizeMode.MIDDLE, hexpand=True, tooltip_text=value), 1, row, 1, 1)
    if job.get('failed'):
        box.add(Gtk.Label(label='Review the preview and run successfully before resuming.', xalign=0, wrap=True))
    controls = Gtk.Box(spacing=8)
    box.add(controls)
    for code, label in [(6, 'Edit sync'), (5, 'Protections'), (3, 'Resume' if job['paused'] else 'Pause'), (4, 'Remove mapping')]:
        button = Gtk.Button(label=label)
        button.connect('clicked', lambda _, response=code: win.response(response))
        if code == 3 and job.get('failed'):
            button.set_sensitive(False)
        if code == 4:
            button.get_style_context().add_class('flat')
            controls.pack_end(button, False, False, 0)
        else:
            controls.add(button)
    box.add(Gtk.Separator())
    return ask(win)


def activity(data):
    if not data['history']:
        return message('Activity', 'No transfers yet.')
    win = dialog('Recent activity', ['Close', 'Latest log'], 'document-open-recent-symbolic', 620)
    store = Gtk.ListStore(str, str, str)
    for stamp, name, ok, _, *source in data['history']:
        account = source[0] if source else accounts.LEGACY['name']
        store.append(['Complete' if ok else 'Failed', f'{account}:{name}', time.strftime('%d %b  %H:%M', time.localtime(stamp))])
    table = Gtk.TreeView(model=store)
    table.get_selection().set_mode(Gtk.SelectionMode.NONE)
    for index, label in enumerate(['Status', 'Transfer', 'Time']):
        cell = Gtk.CellRendererText(xpad=10, ypad=9)
        if index == 1:
            cell.set_property('ellipsize', Pango.EllipsizeMode.MIDDLE)
        column = Gtk.TreeViewColumn(label, cell, text=index)
        column.set_expand(index == 1)
        table.append_column(column)
    win.get_content_area().add(scrolled(table, 310))
    win.show_all()
    try:
        while win.run() == 2:
            log = d.BASE / (data['history'][0][3] + '.log')
            with log.open('rb') as f:
                f.seek(max(0, log.stat().st_size - 24000))
                text = f.read().decode(errors='replace')
            try:
                message('Latest transfer log', text, back=True)
                break
            except Back:
                continue
    finally:
        win.destroy()


def switch_remote(data):
    configured = accounts.configured()
    options = configured.copy()
    for job in data['jobs']:
        if job['account'] not in options:
            options.append(job['account'])
    if not options:
        return message('No remotes found', 'Configure a remote with rclone config, then reopen Drive.')
    options.sort(key=lambda item: item != data['account'])
    labels = [f"{a['name']}:  ·  {a['type']}" + ('  ·  unavailable' if a not in configured else '') for a in options]
    index = select('Choose an rclone remote', labels)
    d.worker('switch', json.dumps(options[index]))


def manage_mapping(job, *, from_list=False):
    def apply_settings(settings, previous):
        if settings[0] == job['mode']:
            d.worker('settings', json.dumps([job, *settings]))
        else:
            preview(job, settings=settings)

    while True:
        choice = folder_dialog(job, back=True) if from_list else folder_dialog(job)
        try:
            if choice == 2:
                preview(job)
            elif choice == 3:
                d.start('resume' if job['paused'] else 'pause', job['id'])
            elif choice == 4 and message('Remove mapping?', 'Both folders and their contents will remain.', 'Remove'):
                d.start('remove', job['id'])
            elif choice == 5:
                protected_preview(job)
            elif choice == 6:
                steps(lambda previous: sync_dialog(job, previous), apply_settings)
            return
        except Back:
            continue


def main(action, job_id=None):
    data = d.load()
    if action == 'switch':
        return switch_remote(data)
    if action in ('upload', 'download', 'add'):
        account = json.loads(job_id) if job_id else data['account']
        if not account:
            return switch_remote(data)
        prefix = accounts.require(account)
    if action == 'upload':
        def upload(folder, src, dst, previous):
            if folder:
                dst = '/'.join(filter(None, [dst, Path(src).name]))
            if message('Upload · skip existing files', f'{src}\n→ {prefix}{dst}', 'Upload'):
                d.start('once', 'Upload', src, dst, json.dumps(account))
        steps(
            lambda previous: select('What would you like to upload?', ['File', 'Folder'], previous),
            lambda folder, previous: local(not folder, previous),
            lambda folder, src, previous: browse(prefix, previous=previous),
            upload,
        )
    elif action == 'download':
        def download(source, destination, previous):
            src, folder = source
            dst = Path(destination) / Path(src).name if folder else Path(destination)
            if message('Download · skip existing files', f'{prefix}{src}\n→ {dst}', 'Download'):
                d.start('once', 'Download', dst, src, json.dumps(account))
        steps(
            lambda previous: browse(prefix, True, previous),
            lambda source, previous: local(previous=previous),
            download,
        )
    elif action == 'add':
        def add(settings, path, remote, previous):
            mode, minutes = settings
            path = d.check_path(path, remote, data['jobs'], account)
            job = dict(id=uuid.uuid4().hex, mode=mode, local=path, remote=remote, account=account,
                       minutes=minutes, identity=d.identity(path), paused=False, ready=False, last=0)
            protected_preview(job, new=True)
        steps(
            sync_dialog,
            lambda settings, previous: local(previous=previous),
            lambda settings, path, previous: browse(prefix, previous=previous),
            add,
        )
    elif action == 'manage':
        if job_id is not None:
            job = next((j for j in data['jobs'] if j['id'] == job_id), None)
            if job is None:
                raise ValueError('This mapping no longer exists. Reopen the Drive menu.')
            return manage_mapping(job)
        if not data['jobs']:
            return main('add')
        steps(
            lambda previous: select('Manage folders', [j['local'] for j in data['jobs']], previous),
            lambda index, previous: manage_mapping(data['jobs'][index], from_list=True),
        )
    elif action == 'activity':
        activity(data)


if __name__ == '__main__':
    os.umask(0o077)
    try:
        main(*sys.argv[1:])
    except Exception as error:
        message('Drive operation stopped', str(error))
