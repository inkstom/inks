"""The `inks_plugin` module: command and event listener base classes,
plugin discovery and dispatch."""

import code
import importlib
import importlib.util
import inspect
import os
import re
import sys
import traceback
import types
import zipfile

import compat
import plugin_host as _host
import inks

# ---------------------------------------------------------------------------
# Base classes


class Command(object):
    def name(self):
        return _command_name(type(self).__name__)

    def is_enabled(self, *args, **kwargs):
        return True

    def is_visible(self, *args, **kwargs):
        return True

    def is_checked(self, *args, **kwargs):
        return False

    def description(self, *args, **kwargs):
        return None

    def want_event(self):
        return False

    def input(self, args):
        return None

    def input_description(self):
        return None


class ApplicationCommand(Command):
    def run(self, **kwargs):
        pass


class WindowCommand(Command):
    def __init__(self, window):
        self.window = window

    def run(self, **kwargs):
        pass


class TextCommand(Command):
    def __init__(self, view):
        self.view = view

    def run(self, edit, **kwargs):
        pass


class EventListener(object):
    pass


class ViewEventListener(object):
    @classmethod
    def is_applicable(cls, settings):
        return True

    @classmethod
    def applies_to_primary_view_only(cls):
        return True

    def __init__(self, view):
        self.view = view


class TextChangeListener(object):
    def __init__(self):
        self.buffer = None

    @classmethod
    def is_applicable(cls, buffer):
        return True

    def attach(self, buffer):
        self.buffer = buffer

    def detach(self):
        self.buffer = None

    def is_attached(self):
        return self.buffer is not None


class CommandInputHandler(object):
    def name(self):
        return _command_name(type(self).__name__.replace('InputHandler', ''))

    def placeholder(self):
        return ''

    def initial_text(self):
        return ''

    def preview(self, arg):
        return ''

    def validate(self, arg):
        return True

    def cancel(self):
        pass

    def confirm(self, arg):
        pass

    def next_input(self, args):
        return None

    def want_event(self):
        return False


class TextInputHandler(CommandInputHandler):
    def description(self, text):
        return text


class ListInputHandler(CommandInputHandler):
    def list_items(self):
        return []

    def description(self, v, text):
        return text


class BackInputHandler(CommandInputHandler):
    pass


# ---------------------------------------------------------------------------
# Registry

all_command_classes = [[], [], []]  # application, window, text
all_callbacks = {}
view_event_listener_classes = []
text_change_listener_classes = []
_view_listeners = {}  # view id -> [instances]
view_event_listeners = _view_listeners  # the name packages look up
_text_listeners = {}  # buffer id -> [TextChangeListener instances]
_event_listeners = []
_plugins = {}  # module name -> module

EVENTS = [
    'on_new', 'on_clone', 'on_load', 'on_pre_close', 'on_close', 'on_pre_save', 'on_post_save',
    'on_modified', 'on_selection_modified', 'on_activated', 'on_deactivated', 'on_query_context',
    'on_query_completions', 'on_hover', 'on_text_command', 'on_window_command', 'on_post_text_command',
    'on_post_window_command', 'on_new_window', 'on_pre_close_window', 'on_exit', 'on_reload',
    'on_load_project', 'on_pre_save_project', 'on_post_save_project', 'on_pre_close_project',
    'on_new_buffer', 'on_close_buffer', 'on_init', 'on_post_move', 'on_pre_move', 'on_revert',
]


def _command_name(clsname):
    name = clsname[:-7] if clsname.endswith('Command') else clsname
    name = re.sub(r'([A-Z]+)([A-Z][a-z])', r'\1_\2', name)
    name = re.sub(r'([a-z\d])([A-Z])', r'\1_\2', name)
    return name.lower()


def _kind(cls):
    if issubclass(cls, TextCommand):
        return 'text'
    if issubclass(cls, WindowCommand):
        return 'window'
    return 'app'


_owner = {}  # registered class -> the plugin module that registered it


def _register_module(module):
    """Registers the plugin classes in a module's namespace, including ones
    it imports from elsewhere (as packages expect), each class once."""
    bases = (ApplicationCommand, WindowCommand, TextCommand, ViewEventListener, EventListener, TextChangeListener)
    for name, obj in list(vars(module).items()):
        if not inspect.isclass(obj) or obj in bases or obj in _owner:
            continue
        if issubclass(obj, (ApplicationCommand, WindowCommand, TextCommand)):
            idx = {'app': 0, 'window': 1, 'text': 2}[_kind(obj)]
            all_command_classes[idx].append(obj)
        elif issubclass(obj, ViewEventListener):
            view_event_listener_classes.append(obj)
        elif issubclass(obj, TextChangeListener):
            text_change_listener_classes.append(obj)
        elif issubclass(obj, EventListener):
            try:
                _event_listeners.append(obj())
            except Exception:
                traceback.print_exc()
                continue
        else:
            continue
        _owner[obj] = module.__name__


def _unregister_module(modname):
    mine = lambda c: _owner.get(c) == modname  # noqa: E731
    for lst in all_command_classes:
        lst[:] = [c for c in lst if not mine(c)]
    view_event_listener_classes[:] = [c for c in view_event_listener_classes if not mine(c)]
    text_change_listener_classes[:] = [c for c in text_change_listener_classes if not mine(c)]
    _event_listeners[:] = [l for l in _event_listeners if not mine(type(l))]
    for vid in list(_view_listeners):
        _view_listeners[vid] = [l for l in _view_listeners[vid] if not mine(type(l))]
    for bid in list(_text_listeners):
        for l in _text_listeners[bid]:
            if mine(type(l)):
                _safe(l.detach, None)
        _text_listeners[bid] = [l for l in _text_listeners[bid] if not mine(type(l))]
    for c in [c for c in _owner if mine(c)]:
        del _owner[c]


def _find_command(name):
    for kind, idx in (('text', 2), ('window', 1), ('app', 0)):
        for cls in reversed(all_command_classes[idx]):
            if _command_name(cls.__name__) == name:
                return kind, cls
    return None, None


# ---------------------------------------------------------------------------
# Plugin loading

def _ensure_package(pkg, path):
    if pkg in sys.modules:
        return
    m = types.ModuleType(pkg)
    m.__path__ = [path]
    m.__package__ = pkg
    sys.modules[pkg] = m


def _load_file(pkg, path, deferred=None):
    """Imports a plugin. plugin_loaded() runs now, or is appended to
    deferred to run once every plugin has been imported (at startup)."""
    mod = os.path.splitext(os.path.basename(path))[0]
    modname = '%s.%s' % (pkg, mod)
    if modname in _plugins:
        _unload(modname)
    spec = importlib.util.spec_from_file_location(modname, path)
    module = importlib.util.module_from_spec(spec)
    module.__package__ = pkg
    sys.modules[modname] = module
    try:
        spec.loader.exec_module(module)
    except Exception:
        sys.modules.pop(modname, None)
        print('Error loading plugin %s:' % modname)
        traceback.print_exc()
        return None
    _plugins[modname] = module
    _register_module(module)
    if hasattr(module, 'plugin_loaded'):
        if deferred is not None:
            deferred.append(module.plugin_loaded)
        else:
            _safe_call(module.plugin_loaded)
    print('loaded plugin %s' % modname)
    return modname


def _safe_call(fn):
    try:
        fn()
    except Exception:
        traceback.print_exc()


def _unload(modname):
    module = _plugins.pop(modname, None)
    if module and hasattr(module, 'plugin_unloaded'):
        try:
            module.plugin_unloaded()
        except Exception:
            traceback.print_exc()
    _unregister_module(modname)
    sys.modules.pop(modname, None)


def _extract_installed(installed, cache):
    """Unzip package archives so they load like folders."""
    out = []
    if not os.path.isdir(installed):
        return out
    for name in sorted(os.listdir(installed)):
        pkg = compat.archive_package_name(name)
        if not pkg:
            continue
        dest = os.path.join(cache, 'Installed', pkg)
        src = os.path.join(installed, name)
        stamp = os.path.join(dest, '.stamp')
        mtime = str(os.path.getmtime(src))
        if not (os.path.isfile(stamp) and open(stamp).read() == mtime):
            try:
                with zipfile.ZipFile(src) as z:
                    z.extractall(dest)
                with open(stamp, 'w') as f:
                    f.write(mtime)
            except Exception:
                traceback.print_exc()
                continue
        out.append((pkg, dest))
    return out


def _package_dirs():
    packages = inks.packages_path()
    dirs = []
    seen = set()
    if os.path.isdir(packages):
        for name in sorted(os.listdir(packages), key=lambda n: (n == 'User', n.lower())):
            p = os.path.join(packages, name)
            if os.path.isdir(p) and not name.startswith('.'):
                dirs.append((name, p))
                seen.add(name)
    for pkg, path in _extract_installed(inks.installed_packages_path(), inks.cache_path()):
        if pkg not in seen:
            dirs.insert(0, (pkg, path))
    return dirs


def _command_list():
    out = []
    for kind, idx in (('app', 0), ('window', 1), ('text', 2)):
        for cls in all_command_classes[idx]:
            out.append({'name': _command_name(cls.__name__), 'kind': kind, 'module': cls.__module__})
    return out


@_host.handler('load_plugins')
def load_plugins():
    packages = inks.packages_path()
    if packages not in sys.path:
        sys.path.insert(0, packages)
    loaded = []
    # Legacy dependencies ship their modules in all/, st3/ or st4/.
    for pkg, path in _package_dirs():
        for sub in ('all', 'st4', 'st3', 'st3_osx_x64', 'st4_py38'):
            p = os.path.join(path, sub)
            if os.path.isdir(p) and p not in sys.path and not os.path.isfile(os.path.join(path, sub + '.py')):
                sys.path.insert(0, p)
    lib = os.path.join(os.path.dirname(inks.packages_path()), 'Lib', 'python3')
    if os.path.isdir(lib) and lib not in sys.path:
        sys.path.insert(0, lib)
    deferred = []
    for pkg, path in _package_dirs():
        _ensure_package(pkg, path)
        for name in sorted(os.listdir(path)):
            if name.endswith('.py') and not name.startswith('.'):
                m = _load_file(pkg, os.path.join(path, name), deferred)
                if m:
                    loaded.append(m)
    for fn in deferred:
        _safe_call(fn)
    _call_listeners('on_init', [])
    return {'plugins': loaded, 'commands': _command_list(), 'events': _event_names(),
            'packages': [p for p, _ in _package_dirs()]}


@_host.handler('reload_plugin')
def reload_plugin(path):
    pkg = os.path.basename(os.path.dirname(path))
    _ensure_package(pkg, os.path.dirname(path))
    if os.path.isfile(path):
        _load_file(pkg, path)
    else:
        _unload('%s.%s' % (pkg, os.path.splitext(os.path.basename(path))[0]))
    return {'commands': _command_list(), 'events': _event_names()}


@_host.handler('settings_changed')
def settings_changed(name):
    inks._settings_file_changed(name)
    return True


def _event_names():
    names = set()
    for l in _event_listeners:
        for e in EVENTS:
            if hasattr(l, e) or hasattr(l, e + '_async'):
                names.add(e)
    for cls in view_event_listener_classes:
        for e in EVENTS:
            if hasattr(cls, e) or hasattr(cls, e + '_async'):
                names.add(e)
    if text_change_listener_classes:
        names.update(('on_text_changed', 'on_load', 'on_activated', 'on_close'))
    return sorted(names)


# ---------------------------------------------------------------------------
# Commands

class _EditContext(object):
    token = 0


@_host.handler('run_command')
def run_command(name, args=None, view=None, window=None, query=None):
    """Run (or query) a plugin command. Returns False if not found."""
    kind, cls = _find_command(name)
    if not cls:
        return {'found': False}
    args = args or {}
    if kind == 'text':
        if not view:
            return {'found': True, 'ran': False}
        inst = cls(inks.View(view))
    elif kind == 'window':
        inst = cls(inks.Window(window))
    else:
        inst = cls()
    if query:
        return {
            'found': True,
            'enabled': bool(_safe(lambda: inst.is_enabled(**args), True)),
            'visible': bool(_safe(lambda: inst.is_visible(**args), True)),
            'checked': bool(_safe(lambda: inst.is_checked(**args), False)),
            'description': _safe(lambda: inst.description(**args), None),
        }
    if not _safe(lambda: inst.is_enabled(**args), True):
        return {'found': True, 'ran': False}
    try:
        if kind == 'text':
            _EditContext.token += 1
            inst.run(inks.Edit(_EditContext.token), **args)
        else:
            inst.run(**args)
    except TypeError as e:
        # A command with required arguments run without them: offer input handlers.
        handler = _safe(lambda: inst.input(args), None)
        if handler is not None:
            _run_input(inst, kind, args, handler)
            return {'found': True, 'ran': True}
        traceback.print_exc()
        return {'found': True, 'ran': False, 'error': str(e)}
    except Exception as e:
        traceback.print_exc()
        return {'found': True, 'ran': False, 'error': str(e)}
    return {'found': True, 'ran': True}


def _run_input(inst, kind, args, handler):
    """Minimal input handler support via quick/input panels."""
    win = inst.window if kind == 'window' else (inst.view.window() if kind == 'text' else inks.active_window())
    arg_name = handler.name()

    def finish(value):
        new_args = dict(args)
        new_args[arg_name] = value
        nxt = _safe(lambda: handler.next_input(new_args), None)
        if nxt is not None:
            _run_input(inst, kind, new_args, nxt)
            return
        if kind == 'text':
            inst.view.run_command(inst.name(), new_args)
        else:
            win.run_command(inst.name(), new_args)

    if isinstance(handler, ListInputHandler):
        items = handler.list_items()
        if isinstance(items, tuple):
            items = items[0]
        captions = []
        values = []
        for it in items:
            if isinstance(it, inks.ListInputItem):
                captions.append(it.text)
                values.append(it.value)
            elif isinstance(it, (list, tuple)):
                captions.append(str(it[0]))
                values.append(it[1])
            else:
                captions.append(str(it))
                values.append(it)
        win.show_quick_panel(captions, lambda i: i >= 0 and finish(values[i]), placeholder=handler.placeholder())
    else:
        win.show_input_panel(handler.placeholder() or arg_name, handler.initial_text(), finish, None, None)


def _safe(fn, default):
    try:
        return fn()
    except Exception:
        return default


# ---------------------------------------------------------------------------
# Events

def _listeners_for_view(view_id):
    if view_id not in _view_listeners:
        view = inks.View(view_id)
        _text_listeners_for(view_id)  # attach buffer listeners before view listeners look for them
        lst = []
        for cls in view_event_listener_classes:
            try:
                if cls.is_applicable(view.settings()):
                    lst.append(cls(view))
            except Exception:
                traceback.print_exc()
        _view_listeners[view_id] = lst
    return _view_listeners[view_id]


def check_view_event_listeners(view):
    _listeners_for_view(view.id())


def _text_listeners_for(buffer_id):
    if buffer_id not in _text_listeners:
        buf = inks.Buffer(buffer_id, inks.View(buffer_id))
        lst = []
        for cls in text_change_listener_classes:
            try:
                if cls.is_applicable(buf):
                    inst = cls()
                    inst.attach(buf)
                    lst.append(inst)
            except Exception:
                traceback.print_exc()
        _text_listeners[buffer_id] = lst
    return _text_listeners[buffer_id]


def _text_changed(buffer_id, raw, change_count=None):
    changes = [inks.TextChange(inks.HistoricPosition(*c[0:5]), inks.HistoricPosition(*c[5:10]), c[12], c[11], c[10])
               for c in raw]
    # The editor may have moved on since; listeners must see the count these
    # changes produced, as they would in a synchronous callback.
    if change_count:
        inks._pinned_change_count[buffer_id] = change_count
    try:
        for l in _text_listeners_for(buffer_id):
            for name in ('on_text_changed', 'on_text_changed_async'):
                fn = getattr(l, name, None)
                if fn:
                    try:
                        fn(changes)
                    except Exception:
                        traceback.print_exc()
    finally:
        inks._pinned_change_count.pop(buffer_id, None)


def _completion_json(it):
    if isinstance(it, inks.CompletionItem):
        fmt = int(it.completion_format)
        return {'label': it.trigger, 'apply': it.completion, 'detail': it.annotation,
                'snippet': fmt == inks.COMPLETION_FORMAT_SNIPPET, 'command': fmt == inks.COMPLETION_FORMAT_COMMAND,
                'keep_prefix': bool(int(it.flags) & inks.COMPLETION_FLAG_KEEP_PREFIX), 'kind': list(it.kind)[:3]}
    if isinstance(it, (list, tuple)):
        trig = str(it[0])
        label, _, detail = trig.partition('\t')
        apply = str(it[1]) if len(it) > 1 else label
        return {'label': label, 'apply': apply, 'detail': detail, 'snippet': '$' in apply}
    return {'label': str(it), 'apply': str(it)}


def _query_completions(view_id, args):
    """Collects completions; a CompletionList filled in later makes the
    answer wait for it (up to a few seconds)."""
    results = _call_listeners('on_query_completions', [inks.View(view_id)] + args, view_id, collect=True)
    out, flags, pending = [], [0], []
    deferred = _host.Deferred()

    def add(items, f):
        flags[0] |= int(f)
        for it in items or []:
            out.append(_completion_json(it))

    def finish():
        deferred.resolve({'items': out, 'flags': flags[0]})

    for r in results:
        if isinstance(r, inks.CompletionList):
            if r.completions is None:
                pending.append(r)
            else:
                add(r.completions, r.flags)
        elif isinstance(r, tuple):
            add(r[0], r[1])
        else:
            add(r, 0)
    if not pending:
        return {'items': out, 'flags': flags[0]}
    left = [len(pending)]

    def arrived(cl):
        add(cl.completions, cl.flags)
        left[0] -= 1
        if left[0] == 0:
            finish()

    for cl in pending:
        cl.target = arrived
    _host.add_timer(finish, 5000)
    return deferred


def _call_listeners(event, args, view_id=None, collect=False):
    results = []
    targets = list(_event_listeners)
    if view_id is not None and view_event_listener_classes:
        targets += _listeners_for_view(view_id)
    for l in targets:
        is_view = isinstance(l, ViewEventListener)
        for name in (event, event + '_async'):
            fn = getattr(l, name, None)
            if not fn:
                continue
            try:
                call_args = args[1:] if (is_view and args and isinstance(args[0], inks.View)) else args
                r = fn(*call_args)
                if collect and r is not None:
                    results.append(r)
            except Exception:
                traceback.print_exc()
    return results


@_host.handler('event')
def event(name, view=None, window=None, args=None):
    args = args or []
    v = inks.View(view) if view else None
    w = inks.Window(window) if window else None
    if name in ('on_new_window', 'on_pre_close_window', 'on_load_project', 'on_pre_save_project', 'on_post_save_project', 'on_pre_close_project'):
        _call_listeners(name, [w])
        return None
    if name == 'on_text_changed':
        _text_changed(view, args[0] if args else [], args[1] if len(args) > 1 else None)
        return None
    if name == 'on_close':
        if view in _view_listeners:
            _call_listeners(name, [v], view)
            _view_listeners.pop(view, None)
        else:
            _call_listeners(name, [v])
        for l in _text_listeners.pop(view, []):
            _safe(l.detach, None)
        return None
    if name == 'on_query_context':
        for r in _call_listeners(name, [v] + args, view, collect=True):
            if r is not None:
                return bool(r)
        return None
    if name == 'on_query_completions':
        return _query_completions(view, args)
    if name == 'on_hover':
        _call_listeners(name, [v] + args, view)
        return None
    if name in ('on_text_command', 'on_window_command'):
        for r in _call_listeners(name, [v or w] + args, view, collect=True):
            if r:
                return list(r)
        return None
    _call_listeners(name, [v] if v else [], view)
    return None


# ---------------------------------------------------------------------------
# Console

_console_ns = {'inks': inks, 'inks_plugin': sys.modules[__name__]}
for _legacy, _own in compat.LEGACY_MODULES.items():
    _console_ns[_legacy] = _console_ns[_own]
_console = code.InteractiveInterpreter(_console_ns)


@_host.handler('eval')
def console_eval(source, window=None, view=None):
    _console_ns['window'] = inks.Window(window) if window else None
    _console_ns['view'] = inks.View(view) if view else None
    try:
        compiled = code.compile_command(source, '<console>', 'single')
    except SyntaxError:
        traceback.print_exc(limit=0)
        return True
    if compiled is None:
        # Incomplete input (e.g. a block opener): run as a statement block.
        compiled = compile(source, '<console>', 'exec')
    _console.runcode(compiled)
    return True
