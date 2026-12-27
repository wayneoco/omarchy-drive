"""Shared GTK presentation for the Drive widget's short-lived windows."""
from functools import lru_cache
from pathlib import Path
import re
import subprocess as sp

import gi
gi.require_version('Gtk', '3.0')
gi.require_version('Gdk', '3.0')
from gi.repository import Gdk, Gtk, Pango


@lru_cache(maxsize=1)
def style():
    try:
        raw = sp.check_output(['omarchy', 'theme', 'color', '--all'], text=True, timeout=2)
    except (sp.SubprocessError, OSError):
        return  # The desktop GTK theme remains usable without Omarchy.
    palette = {}
    for line in raw.splitlines():
        key, _, value = line.partition('\t')
        if re.fullmatch('#[0-9a-fA-F]{6}', value):
            palette[key] = value
    if not {'background', 'foreground', 'accent'} <= palette.keys():
        return
    definitions = ''.join(f'@define-color drive_{key} {value};\n' for key, value in (
        ('bg', palette['background']), ('fg', palette['foreground']),
        ('accent', palette['accent']), ('danger', palette.get('red', palette['accent'])),
    ))
    css = Gtk.CssProvider()
    css.load_from_data((definitions + Path(__file__).with_name('dialogs.css').read_text()).encode())
    Gtk.StyleContext.add_provider_for_screen(Gdk.Screen.get_default(), css, Gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)


def styled(widget, *classes):
    for name in classes:
        widget.get_style_context().add_class(name)
    return widget


def label(text, *classes, **kwargs):
    return styled(Gtk.Label(label=text, xalign=0, **kwargs), *classes)


def hint(text):
    return label(text, 'secondary', wrap=True, max_width_chars=56, wrap_mode=Pango.WrapMode.WORD_CHAR)


BACK = 100


class Back(Exception):
    """Return to the previous step instead of cancelling the flow."""


def add_back(win):
    button = win.add_button('← Back', BACK)
    if isinstance(button.get_parent(), Gtk.ButtonBox):
        button.get_parent().set_child_secondary(button, True)
    button.set_tooltip_text('Previous step (Alt+Left)')

    def shortcut(_, event):
        if event.keyval == Gdk.KEY_Left and event.state & Gdk.ModifierType.MOD1_MASK:
            win.response(BACK)
            return True
        return False

    win.connect('key-press-event', shortcut)


def accepted(response):
    if response == BACK:
        raise Back
    if response != 2:
        raise SystemExit


def dialog(title, choices, icon='folder-remote-symbolic', width=540, *, back=False):
    style()
    win = Gtk.Dialog(title=title, use_header_bar=False)
    win.set_border_width(20)
    win.set_default_size(width, -1)
    win.set_resizable(False)
    box = win.get_content_area()
    box.set_spacing(14)
    header = Gtk.Box(spacing=14)
    header.add(styled(Gtk.Image.new_from_icon_name(icon, Gtk.IconSize.LARGE_TOOLBAR), 'badge'))
    titles = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=3, hexpand=True)
    titles.add(label('OMARCHY DRIVE', 'eyebrow'))
    titles.add(label(title, 'title', ellipsize=Pango.EllipsizeMode.END, max_width_chars=42))
    header.add(titles)
    box.add(header)
    if back:
        add_back(win)
    for n, choice in enumerate(choices, 1):
        button = win.add_button(choice, n)
        if choice == 'Remove':
            styled(button, 'destructive-action')
        elif n == len(choices) and choice not in ('Cancel', 'Close'):
            styled(button, 'suggested-action')
    return win


def ask(win):
    win.show_all()
    result = win.run()
    win.destroy()
    while Gtk.events_pending():
        Gtk.main_iteration_do(False)
    if result == BACK:
        raise Back
    return result


def scrolled(child, height):
    scroll = styled(Gtk.ScrolledWindow(min_content_height=height), 'surface')
    scroll.set_policy(Gtk.PolicyType.AUTOMATIC, Gtk.PolicyType.AUTOMATIC)
    scroll.add(child)
    return scroll


def document(text, height):
    view = Gtk.TextView(editable=False, cursor_visible=False, monospace=True, wrap_mode=Gtk.WrapMode.WORD_CHAR,
                        left_margin=12, right_margin=12, top_margin=12, bottom_margin=12)
    view.get_buffer().set_text(text)
    return scrolled(view, height)


def review(mode, warning, details, confirm):
    win = dialog(mode + ' · Transfer preview', ['Cancel', confirm], 'view-list-symbolic', 680, back=True)
    box = win.get_content_area()
    box.add(label(warning, 'notice', wrap=True, max_width_chars=62))
    box.add(label('Transfer details', 'section'))
    box.add(document(details, 280))
    return ask(win) == 2


def message(title, text, confirm=None, *, back=False):
    large = len(text) > 360 or text.count('\n') > 5 or 'log' in title.lower()
    icon = {'Upload': 'go-up-symbolic', 'Download': 'go-down-symbolic', 'Remove': 'dialog-warning-symbolic'}.get(confirm)
    if not icon:
        icon = 'dialog-warning-symbolic' if 'stopped' in title else 'document-properties-symbolic'
    win = dialog(title, ['Cancel', confirm] if confirm else ['Close'], icon, 680 if large else 510,
                 back=back or bool(confirm))
    box = win.get_content_area()
    if large:
        box.add(document(text[:64000], 340))
    else:
        box.add(label(text, 'notice', wrap=True, max_width_chars=48, selectable=True,
                      wrap_mode=Pango.WrapMode.WORD_CHAR))
    return ask(win) == 2
