"""inks plugin host.

Runs Python plugins written against the `inks` / `inks_plugin` API.
Talks to the editor over stdin/stdout using one JSON object per line:

  editor -> host   {"id": n, "method": m, "params": {...}}
  host -> editor   {"id": n, "result": r} | {"id": n, "error": msg}
  host -> editor   {"rid": n, "method": m, "params": {...}}   (API calls)
  editor -> host   {"rid": n, "result": r} | {"rid": n, "error": msg}
  host -> editor   {"method": "log", "params": {"text": s}}   (notifications)

API calls may come from any thread; a reader thread routes the answers.
"""

import io
import json
import os
import queue
import sys
import threading
import time
import traceback

_out = os.fdopen(os.dup(1), 'w', encoding='utf-8', buffering=1)
_out_lock = threading.Lock()
_in_fd = 0
_next_rid = 0
_rid_lock = threading.Lock()
_waiters = {}  # rid -> [Event, response] for calls made off the main thread
_early = {}  # rid -> answer that arrived while a nested main-thread call waited
_waiting = []  # rids the main thread is waiting for, innermost last
_backlog = []  # editor requests put off until the main thread is free
_inbox = queue.Queue()  # messages for the main thread
_WAKE = object()
_main_thread = threading.main_thread()
_timers = []  # (due, seq, fn)
_timer_seq = 0
_timer_lock = threading.Lock()


class RemoteError(Exception):
    pass


def _send(obj):
    data = json.dumps(obj, ensure_ascii=False) + '\n'
    with _out_lock:
        _out.write(data)
        _out.flush()


def notify(method, **params):
    _send({'method': method, 'params': params})


class _LogStream(io.TextIOBase):
    """Routes print() output from plugins to the editor console."""

    def __init__(self, kind):
        self.kind = kind

    def writable(self):
        return True

    def write(self, s):
        if s:
            notify('log', text=s, kind=self.kind)
        return len(s)


sys.stdout = _LogStream('out')
sys.stderr = _LogStream('err')


def _reader():
    """Reads editor messages: answers to calls from other threads go to
    their waiter, everything else to the main thread."""
    buf = b''
    while True:
        chunk = os.read(_in_fd, 65536)
        if not chunk:
            _inbox.put({'method': 'exit'})  # editor went away
            time.sleep(2)
            os._exit(0)
        buf += chunk
        while b'\n' in buf:
            line, buf = buf.split(b'\n', 1)
            if not line.strip():
                continue
            msg = json.loads(line.decode('utf-8'))
            if msg.get('rid') is not None and 'method' not in msg:
                with _rid_lock:
                    w = _waiters.pop(msg['rid'], None)
                if w is not None:
                    w[1] = msg
                    w[0].set()
                    continue
            _inbox.put(msg)


def _result(msg):
    if 'error' in msg:
        raise RemoteError(msg['error'])
    return msg.get('result')


def call(method, **params):
    """Synchronous call into the editor, from any thread. On the main thread,
    editor requests the call causes (tagged "nested" with its rid) are
    handled meanwhile; other requests wait until the current one is done, so
    events are seen in order."""
    global _next_rid
    on_main = threading.current_thread() is _main_thread
    with _rid_lock:
        _next_rid += 1
        rid = _next_rid
        if not on_main:
            w = _waiters[rid] = [threading.Event(), None]
    _send({'rid': rid, 'method': method, 'params': params})
    if not on_main:
        w[0].wait()
        return _result(w[1])
    _waiting.append(rid)
    try:
        while True:
            if rid in _early:
                return _result(_early.pop(rid))
            msg = _next_nested()
            if msg is _WAKE:
                continue
            if msg.get('rid') is not None and 'method' not in msg:
                # An outer call's answer can arrive while a nested call waits.
                _early[msg['rid']] = msg
            elif msg.get('nested') in _waiting:
                _dispatch(msg)
            else:
                _backlog.append(msg)
    finally:
        _waiting.pop()


def _next_nested():
    for i, msg in enumerate(_backlog):
        if msg.get('nested') in _waiting:
            del _backlog[i]
            return msg
    return _inbox.get()


def add_timer(fn, delay_ms):
    global _timer_seq
    with _timer_lock:
        _timer_seq += 1
        _timers.append((time.monotonic() + max(0, delay_ms or 0) / 1000.0, _timer_seq, fn))
        _timers.sort(key=lambda t: t[:2])
    if threading.current_thread() is not _main_thread:
        _inbox.put(_WAKE)


def _run_timers():
    now = time.monotonic()
    while True:
        with _timer_lock:
            if not _timers or _timers[0][0] > now:
                return
            _, _, fn = _timers.pop(0)
        try:
            fn()
        except Exception:
            traceback.print_exc()


class Deferred(object):
    """Returned by a handler whose answer comes later (resolve())."""

    def __init__(self):
        self._id = None
        self._value = None
        self._done = False

    def _bind(self, mid):
        self._id = mid
        if self._done:
            _send({'id': mid, 'result': self._value})

    def resolve(self, value):
        if self._done:
            return
        self._done, self._value = True, value
        if self._id is not None:
            _send({'id': self._id, 'result': value})


_handlers = {}


def handler(name):
    def wrap(fn):
        _handlers[name] = fn
        return fn
    return wrap


def _dispatch(msg):
    method = msg.get('method')
    if method is None:
        return  # stray response
    mid = msg.get('id')
    fn = _handlers.get(method)
    try:
        if fn is None:
            raise Exception('unknown method %s' % method)
        result = fn(**(msg.get('params') or {}))
        if isinstance(result, Deferred):
            result._bind(mid)
        elif mid is not None:
            _send({'id': mid, 'result': result})
    except Exception as e:
        tb = traceback.format_exc()
        if mid is not None:
            _send({'id': mid, 'error': '%s: %s' % (type(e).__name__, e), 'traceback': tb})
        else:
            sys.stderr.write(tb)


@handler('exit')
def _exit():
    """Lets listeners clean up (on_exit), then ends the host."""
    try:
        import inks_plugin
        inks_plugin._call_listeners('on_exit', [])
    finally:
        os._exit(0)


def main():
    here = os.path.dirname(os.path.abspath(__file__))
    if here not in sys.path:
        sys.path.insert(0, here)
    import inks_plugin  # noqa: F401  (registers handlers)
    import compat
    compat.install_module_aliases()
    threading.Thread(target=_reader, name='inks-reader', daemon=True).start()
    notify('ready', version=sys.version.split()[0])
    while True:
        timeout = None
        with _timer_lock:
            if _timers:
                timeout = max(0, _timers[0][0] - time.monotonic())
        try:
            msg = _backlog.pop(0) if _backlog else _inbox.get(timeout=timeout)
        except queue.Empty:
            msg = None
        if msg is not None and msg is not _WAKE:
            _dispatch(msg)
        _run_timers()


if __name__ == '__main__':
    sys.modules['plugin_host'] = sys.modules['__main__']
    main()
