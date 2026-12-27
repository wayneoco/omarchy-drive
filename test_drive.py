import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import Mock, call, patch

sys.path.insert(0, str(Path(__file__).parent / 'community.omarchy-drive'))
import drive
import accounts


class TestDrive(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name)
        for name in ('local', 'remote'):
            (root / name).mkdir()
        self.local = root / 'local'
        self.remote = root / 'remote'
        self.first = {'name': 'firsttest', 'type': 'alias'}
        self.second = {'name': 'secondtest', 'type': 'alias'}
        self.other = root / 'other'
        self.other.mkdir()
        self.config = root / 'rclone.conf'
        self.config.write_text(f'[firsttest]\ntype = alias\nremote = {root}\n'
                               f'[secondtest]\ntype = alias\nremote = {self.other}\n')
        self.job = dict(local=str(self.local), remote='remote', account=self.first, ready=False, mode='Backup',
                        identity=drive.identity(self.local), id='test', minutes=15, last=0, paused=False)
        for p in [patch.dict(os.environ, HOME=str(root), RCLONE_CONFIG=str(self.config)),
                  patch.object(drive, 'BASE', root / 'state'),
                  patch.object(accounts, 'LEGACY', self.first), patch.object(drive, 'notify')]:
            p.start()
            self.addCleanup(p.stop)
        drive.worker('init')

    def run_job(self):
        subprocess.run(['rclone', *drive.command(self.job, reviewed=True)], check=True, capture_output=True)

    def test_copy_and_mirror(self):
        (self.local / 'a').write_text('hello')
        (self.remote / 'b').touch()
        self.run_job()
        self.assertEqual((self.remote / 'a').read_text(), 'hello')
        self.assertTrue((self.remote / 'b').exists())
        self.job['mode'] = 'Mirror'
        self.run_job()
        self.assertFalse((self.remote / 'b').exists())

    def test_bisync(self):
        self.job['mode'] = 'Two-way'
        (self.local / 'a').touch()
        (self.remote / 'b').touch()
        self.run_job()
        self.assertTrue((self.local / 'b').exists())
        self.assertTrue((self.remote / 'a').exists())
        self.job['ready'] = True
        self.assertNotIn('--resync-mode', drive.command(self.job))
        (self.remote / 'c').touch()
        self.run_job()
        self.assertTrue((self.local / 'c').exists())

    def test_mapping_boundaries(self):
        for remote in ['', '../x', 'remote/', 'remote/child']:
            with self.assertRaises(ValueError):
                drive.check_path(self.remote, remote, [self.job], self.first)
        with self.assertRaises(ValueError):
            drive.check_path(self.local, 'another', [self.job], self.first)

    def test_schedule(self):
        self.job.update(ready=True, mode='Download')
        drive.save(dict(jobs=[self.job], history=[]))
        (self.remote / 'a').touch()
        drive.worker('due')
        self.assertTrue((self.local / 'a').exists())
        drive.worker('due')
        self.assertEqual(len(drive.load()['history']), 1)
        drive.worker('pause', 'test')
        drive.worker('all')
        self.assertEqual(len(drive.load()['history']), 1)

    def test_empty_mapping_waits_then_starts_from_local(self):
        self.job.update(mode='Two-way', versions=True, exclude=['*.tmp'])
        (self.remote / 'empty').mkdir()
        (self.local / 'skip.tmp').touch()
        drive.worker('add', json.dumps(self.job))
        drive.worker('all')
        data = drive.load()
        job = data['jobs'][0]
        self.assertTrue(job['waiting'] and job['ready'] and not job['paused'])
        self.assertEqual(data['history'], [])
        drive.notify.assert_not_called()
        self.assertFalse((drive.BASE / 'test').exists())
        (self.local / 'first').write_text('hello')
        job['last'] = 0
        drive.save(data)
        drive.worker('due')
        self.assertEqual((self.remote / 'first').read_text(), 'hello')
        self.assertFalse((self.remote / 'skip.tmp').exists())
        self.assertFalse(drive.load()['jobs'][0].get('waiting'))
        (self.local / 'first').unlink()
        drive.worker('all')
        self.assertTrue(drive.load()['jobs'][0]['paused'])
        self.assertTrue((self.remote / 'first').exists())

    def test_empty_mapping_starts_from_remote(self):
        self.job.update(mode='Two-way')
        drive.worker('add', json.dumps(self.job))
        (self.remote / 'first').touch()
        drive.worker('all')
        self.assertTrue((self.local / 'first').exists())
        self.assertNotIn('--resync-mode', drive.command(drive.load()['jobs'][0]))

    def test_both_populated_while_waiting_require_review(self):
        self.job.update(mode='Two-way')
        drive.worker('add', json.dumps(self.job))
        (self.remote / 'a').touch()
        (self.local / 'b').touch()
        drive.worker('all')
        job = drive.load()['jobs'][0]
        self.assertTrue(job['paused'] and job['failed'] and job['waiting'])
        self.assertFalse((self.local / 'a').exists() or (self.remote / 'b').exists())
        drive.worker('run', json.dumps([job, [], False]))
        self.assertTrue((self.local / 'a').exists() and (self.remote / 'b').exists())
        self.assertFalse(drive.load()['jobs'][0].get('waiting'))

    def test_missing_remote_is_not_empty(self):
        self.job.update(mode='Two-way')
        self.remote.rmdir()
        drive.worker('add', json.dumps(self.job))
        job = drive.load()['jobs'][0]
        self.assertTrue(job['paused'] and job['failed'])
        self.assertFalse(job.get('waiting') or self.remote.exists())

    def test_unattended_deletion_requires_review(self):
        self.job.update(mode='Two-way', versions=True)
        for n in range(21):
            (self.local / str(n)).write_text('original')
        drive.worker('add', json.dumps(self.job))
        self.assertTrue(drive.load()['jobs'][0]['ready'])
        (self.local / '1').unlink()
        drive.worker('all')
        job = drive.load()['jobs'][0]
        self.assertTrue(job['paused'] and job['blocked'])
        self.assertTrue((self.remote / '1').exists())
        drive.worker('run', json.dumps([job, [], True]))
        job = drive.load()['jobs'][0]
        self.assertTrue(job['paused'] and not job['failed'])
        self.assertFalse((self.remote / '1').exists())
        archive = self.local.parent / drive.ARCHIVE / job['id']
        self.assertEqual(next(archive.glob('*/1')).read_text(), 'original')
        drive.worker('resume', 'test')
        (self.remote / '2').unlink()
        drive.worker('all')
        self.assertTrue(drive.load()['jobs'][0]['blocked'])
        self.assertTrue((self.local / '2').exists())

    def test_filter_change_and_local_versions(self):
        self.job.update(mode='Two-way')
        # Bisync refuses edits to 100% of a tree; retain an unchanged file.
        (self.local / 'stable').touch()
        (self.local / 'a').write_text('original')
        (self.local / 'cache.tmp').write_text('ignore')
        drive.worker('add', json.dumps(self.job))
        old = drive.load()['jobs'][0]
        (self.local / 'cache.tmp').unlink()
        drive.worker('run', json.dumps([old, ['*.tmp', '.git/**'], True]))
        current = drive.load()['jobs'][0]
        self.assertTrue(current['ready'] and current['baseline'])
        self.assertTrue((self.remote / 'cache.tmp').exists())
        self.assertFalse((self.local / 'cache.tmp').exists())
        (self.remote / 'a').write_text('replacement data')
        (self.remote / 'skip.tmp').touch()
        drive.worker('all')
        self.assertEqual((self.local / 'a').read_text(), 'replacement data')
        self.assertFalse((self.local / 'skip.tmp').exists())
        saved = Path(drive.versions(current)[0])
        self.assertEqual(next(saved.glob('*/a')).read_text(), 'original')
        drive.worker('run', json.dumps([old, [], False]))
        self.assertTrue(drive.load()['jobs'][0]['versions'])

    def test_one_way_versions_and_reserved_archive(self):
        with self.assertRaises(ValueError):
            drive.check_path(self.local, drive.ARCHIVE + '/test', [], self.first)
        self.job.update(versions=True, exclude=['*.tmp'])
        (self.local / 'doc').write_text('updated')
        (self.local / 'cache.tmp').touch()
        (self.remote / 'doc').write_text('one')
        self.run_job()
        self.assertFalse((self.remote / 'cache.tmp').exists())
        (self.local / 'doc').write_text('another update')
        self.run_job()
        archive = self.local.parent / drive.ARCHIVE / self.job['id']
        self.assertEqual({p.read_text() for p in archive.glob('*/doc')}, {'one', 'updated'})
        self.job['mode'] = 'Mirror'
        with self.assertRaises(ValueError):
            drive.command(self.job)
        (self.remote / 'keep.tmp').touch()
        self.run_job()
        self.assertTrue((self.remote / 'keep.tmp').exists())

    def test_schedule_edit_does_not_transfer_or_reset_history(self):
        job = dict(self.job, ready=True, mode='Two-way', baseline='keep', versions=True,
                   exclude=['*.tmp'], paused=True, waiting=True, minutes=0)
        drive.save(dict(jobs=[job], history=[]))
        with patch.object(drive, 'set_timer') as timer, patch.object(drive, 'run') as run:
            drive.worker('settings', json.dumps([job, 'Two-way', 60]))
            updated = drive.load()['jobs'][0]
            self.assertEqual(updated, dict(job, minutes=60))
            timer.assert_called_once_with(True)
            drive.worker('settings', json.dumps([job, 'Backup', 15]))
            self.assertEqual(drive.load()['jobs'][0], updated)  # stale editor
            drive.worker('settings', json.dumps([updated, 'Two-way', 0]))
            self.assertEqual(timer.call_args_list, [call(True), call(False)])
            self.assertEqual(drive.load()['jobs'][0], job)
            run.assert_not_called()

    def test_manual_edit_keeps_shared_timer_and_rejects_scheduled_mirror(self):
        other = dict(self.job, id='other')
        drive.save(dict(jobs=[self.job, other], history=[]))
        with patch.object(drive, 'set_timer') as timer:
            with self.assertRaises(ValueError):
                drive.worker('settings', json.dumps([self.job, 'Mirror', 60]))
            drive.worker('settings', json.dumps([self.job, 'Backup', 0]))
            timer.assert_not_called()
            self.assertEqual(drive.load()['jobs'][1], other)

    def test_mode_edit_preserves_mapping_and_starts_new_two_way_baseline(self):
        job = dict(self.job, ready=True, mode='Two-way', baseline='old', versions=True,
                   exclude=['*.tmp'], paused=True, waiting=True)
        drive.save(dict(jobs=[job], history=[]))
        (self.local / 'file').write_text('example')
        (self.local / 'skip.tmp').touch()
        drive.worker('settings', json.dumps([job, 'Backup', 60]))
        backup = drive.load()['jobs'][0]
        self.assertTrue(backup['paused'] and backup['ready'] and not backup['failed'])
        self.assertNotIn('waiting', backup)
        self.assertTrue((self.remote / 'file').exists())
        self.assertFalse((self.remote / 'skip.tmp').exists())
        (self.remote / 'second').touch()
        drive.worker('settings', json.dumps([backup, 'Two-way', 15]))
        merged = drive.load()['jobs'][0]
        self.assertTrue((self.local / 'second').exists())
        self.assertNotEqual(merged['baseline'], 'old')
        for key in ('id', 'account', 'local', 'remote', 'identity', 'versions', 'exclude', 'paused'):
            self.assertEqual(merged[key], job[key])

    def test_cancel_mode_preview_leaves_settings_unchanged(self):
        import manage
        drive.save(dict(jobs=[self.job], history=[]))
        with patch.object(manage, 'fetch', return_value='Preview') as fetch, \
                patch.object(manage, 'review', return_value=False), patch.object(drive, 'start') as start:
            manage.preview(self.job, settings=('Mirror', 0))
            self.assertIn('--dry-run', fetch.call_args.args[0])
            start.assert_not_called()
            self.assertEqual(drive.load()['jobs'], [self.job])

    def test_back_from_mode_preview_restores_settings_then_returns_to_folder(self):
        import manage
        with patch.object(manage, 'folder_dialog', side_effect=[6, 1]) as folder, \
                patch.object(manage, 'sync_dialog', side_effect=[('Mirror', 0), manage.Back]) as edit, \
                patch.object(manage, 'fetch', return_value='Preview'), \
                patch.object(manage, 'review', side_effect=manage.Back), patch.object(drive, 'start') as start:
            manage.manage_mapping(self.job)
            self.assertEqual(folder.call_count, 2)
            edit.assert_called_with(self.job, ('Mirror', 0))
            start.assert_not_called()

    def test_back_from_protection_preview_only_submits_final_draft(self):
        import manage
        draft = drive.configure(self.job, ['*.tmp'], True)
        final = drive.configure(self.job, ['*.log'], True)
        with patch.object(manage, 'protections', side_effect=[draft, final]) as form, \
                patch.object(manage, 'fetch', return_value='Preview'), \
                patch.object(manage, 'review', side_effect=[manage.Back, True]), patch.object(drive, 'start') as start:
            manage.protected_preview(self.job)
            form.assert_called_with(self.job, False, draft)
            start.assert_called_once_with('run', json.dumps([self.job, ['*.log'], True]))

    def test_upload_back_revisits_destination_without_starting_transfer(self):
        import manage
        with patch.object(manage, 'select', return_value=0) as select, \
                patch.object(manage, 'local', return_value='/tmp/example') as pick, \
                patch.object(manage, 'browse', side_effect=['Docs', 'Other']) as browse, \
                patch.object(manage, 'message', side_effect=[manage.Back, False]), patch.object(drive, 'start') as start:
            manage.main('upload')
            select.assert_called_once()
            pick.assert_called_once()
            browse.assert_called_with('firsttest:', previous='Docs')
            start.assert_not_called()

    def test_back_invalidates_dependent_selections(self):
        import manage
        first = Mock(side_effect=['A', 'B'])
        second = Mock(side_effect=['old', manage.Back, 'new'])
        last = Mock(side_effect=[manage.Back, True])
        self.assertTrue(manage.steps(first, second, last))
        self.assertEqual(second.call_args_list, [call('A', previous=None), call('A', previous='old'),
                                                 call('B', previous=None)])
        last.assert_called_with('B', 'new', previous=None)

    def test_direct_folder_actions_use_stable_id(self):
        import manage
        first = self.job
        second = dict(first, id='other', local=str(self.remote))
        drive.save(dict(jobs=[first, second], history=[]))
        with patch.object(manage, 'folder_dialog', return_value=3) as dialog, patch.object(drive, 'start') as start:
            manage.main('manage', 'other')
            dialog.assert_called_once_with(second)
            start.assert_called_once_with('pause', 'other')
            with self.assertRaises(ValueError):
                manage.main('manage', 'gone')
            self.assertEqual(start.call_count, 1)

    def test_switch_keeps_legacy_baseline_and_separates_jobs(self):
        legacy = dict(self.job, ready=True, baseline='previous', versions=True)
        del legacy['account']
        drive.save(dict(jobs=[legacy], history=[]))
        drive.worker('switch', json.dumps(self.second))
        state = drive.load()
        self.assertEqual(state['account'], self.second)
        self.assertEqual(state['jobs'], [dict(legacy, account=self.first)])
        source = self.local.parent / 'second-local'
        source.mkdir()
        (source / 'test').write_text('second')
        (self.local / 'test').write_text('first')
        second = dict(self.job, account=self.second, id='other', local=str(source),
                      identity=drive.identity(source), versions=True)
        drive.worker('add', json.dumps(second))
        (source / 'test').write_text('second update')
        drive.worker('all')
        self.assertFalse((self.remote / 'test').exists())
        self.assertEqual((self.other / 'remote/test').read_text(), 'second update')
        saved = self.other / drive.ARCHIVE / second['id']
        self.assertEqual(next(saved.glob('*/test')).read_text(), 'second')
        drive.worker('due')
        self.assertEqual((self.remote / 'test').read_text(), 'first')
        with self.assertRaises(ValueError):
            drive.check_path(self.local, 'unrelated', [state['jobs'][0]], self.second)

    def test_unavailable_remote_never_falls_back(self):
        for account in [{'name': 'missing', 'type': 'alias'}, dict(self.first, type='drive')]:
            job = dict(self.job, ready=True, account=account)
            drive.save(dict(jobs=[job], history=[], account=self.second))
            with patch.object(drive, 'run') as run:
                drive.worker('due')
                run.assert_not_called()
            paused = drive.load()['jobs'][0]
            self.assertTrue(paused['failed'] and paused['paused'])
            self.assertEqual(paused['account'], account)

    def test_manual_copy_keeps_chosen_remote_after_switch(self):
        (self.local / 'doc').write_text('selected')
        drive.worker('once', 'Upload', str(self.local), 'remote', json.dumps(self.second))
        self.assertFalse((self.remote / 'doc').exists())
        destination = self.local.parent / 'download'
        drive.worker('once', 'Download', str(destination), 'remote', json.dumps(self.second))
        self.assertEqual((destination / 'doc').read_text(), 'selected')
        self.assertEqual(drive.load()['history'][0][4], 'secondtest')

    def test_discovery_and_quota(self):
        self.assertIn(self.second, accounts.configured())
        self.assertIsNone(accounts.default([self.second]))
        google = {'name': 'work account', 'type': 'drive'}
        self.assertEqual(accounts.default([self.second, google]), google)
        with patch.object(accounts, 'configured', return_value=[google]), \
                patch.object(accounts.sp, 'run', return_value=subprocess.CompletedProcess([], 1)) as query:
            self.assertEqual(accounts.quota(google), {'unavailable': True})
            self.assertEqual(query.call_args.args[0][2], 'work account:')
        with self.assertRaises(ValueError):
            accounts.require({'name': ':local:', 'type': 'local'})

    def test_browser_navigation_and_download(self):
        import manage
        folder = ('folder-symbolic', 'Reports', True, '')
        file = ('text-x-generic-symbolic', 'Report & notes.pdf', False, '10 kB')
        win = Mock()
        choose = Mock(side_effect=[(5, folder), (2, file)])
        with patch.object(manage, 'browser_window', return_value=(win, choose)) as create:
            self.assertEqual(manage.browse('firsttest:', True), ('Reports/Report & notes.pdf', False))
            create.assert_called_once_with(True, 'firsttest:', None)
            self.assertEqual(choose.call_args_list, [call('', False), call('Reports', False)])
            win.destroy.assert_called_once_with()
        choose = Mock(side_effect=[(5, folder), (3, None), (2, None)])
        with patch.object(manage, 'browser_window', return_value=(win, choose)) as create:
            self.assertEqual(manage.browse('firsttest:'), '')
            create.assert_called_once_with(False, 'firsttest:', None)

    def test_browser_closes_on_cancel_during_load(self):
        import manage
        win = Mock()
        with patch.object(manage, 'browser_window', return_value=(win, Mock(side_effect=SystemExit))):
            with self.assertRaises(SystemExit):
                manage.browse('firsttest:', True)
            win.destroy.assert_called_once_with()

    def test_markup_is_plain(self):
        qml = (Path(drive.__file__).parent / 'BarWidget.qml').read_text()
        dashboard = (Path(drive.__file__).parent / 'Dashboard.qml').read_text()
        self.assertIn('textFormat: Text.PlainText', dashboard)
        self.assertIn('tooltipText: strings.t("title")', qml)
        with patch.object(drive, 'notify') as notify:
            (self.local / '<img src=x>').touch()
            drive.worker('once', 'Upload', str(self.local / '<img src=x>'), 'remote', json.dumps(self.first))
            notify.assert_called_once_with('Transfer complete')
