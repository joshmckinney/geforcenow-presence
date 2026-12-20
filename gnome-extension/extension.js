import Gio from 'gi://Gio';
import GLib from 'gi://GLib';
import { Extension } from 'resource:///org/gnome/shell/extensions/extension.js';
import * as Main from 'resource:///org/gnome/shell/ui/main.js';

const IFACE = `
<node>
  <interface name="com.geforcenow.WindowTitles">
    <method name="GetGFNTitle">
      <arg type="s" direction="out" name="title"/>
    </method>
    <method name="GetWindowTitles">
      <arg type="s" direction="out" name="windows_json"/>
    </method>
    <method name="ToggleComms">
      <arg type="s" direction="in" name="preferred_client"/>
      <arg type="s" direction="out" name="target"/>
    </method>
    <method name="ShowOSD">
      <arg type="s" direction="in" name="label"/>
      <arg type="s" direction="in" name="icon_name"/>
      <arg type="b" direction="out" name="ok"/>
    </method>
    <signal name="TitleChanged"/>
  </interface>
</node>`;

const COMMS_HINTS = [
    'vesktop',
    'discord',
    'equibop',
    'legcord',
    'armcord',
    'webcord',
    'dorion',
];

function isCommsWindow(win, preferredClient) {
    const cls = (win.get_wm_class() || '').toLowerCase();
    const title = (win.get_title() || '').toLowerCase();
    if (cls.includes('geforcenow-presence') || title.includes('geforcenow-presence')) {
        return false;
    }
    const pref = (preferredClient || '').trim().toLowerCase();
    if (pref && pref !== 'auto') {
        if (cls.includes(pref) || title.includes(pref)) {
            return true;
        }
    }
    return COMMS_HINTS.some(h => cls.includes(h) || title.endsWith(`- ${h}`) || title === h);
}

function hasAllowedHost(text, allowedHosts) {
    const tokens = (text || '').toLowerCase().split(/[\s"'<>()[\]{}|,;]+/).filter(Boolean);
    for (const token of tokens) {
        const candidates = token.includes('://') ? [token] : [token, `https://${token}`];
        for (const candidate of candidates) {
            try {
                const hostname = new URL(candidate).hostname.toLowerCase();
                if (allowedHosts.includes(hostname)) {
                    return true;
                }
            } catch (_) {
                // Ignore non-URL tokens
            }
        }
    }
    return false;
}

function isGFNWindow(win) {
    const cls = (win.get_wm_class() || '').toLowerCase();
    const title = (win.get_title() || '').toLowerCase();
    if (cls.includes('geforcenow-presence') || title.includes('geforcenow-presence')) {
        return false;
    }
    const allowedHosts = ['play.geforcenow.com'];
    return cls.includes('geforce') ||
        cls.includes('geforcenow') ||
        hasAllowedHost(cls, allowedHosts) ||
        hasAllowedHost(title, allowedHosts) ||
        title.includes('geforce now');
}

export default class WindowTitleServerExtension extends Extension {
    _dbusId = null;
    _displayCreatedId = null;
    _windowSignals = new Map();
    _commsFloatingWin = null;
    _previousWin = null;

    _emitTitleChanged() {
        try {
            Gio.DBus.session.emit_signal(
                null,
                '/com/geforcenow/WindowTitles',
                'com.geforcenow.WindowTitles',
                'TitleChanged',
                null
            );
        } catch (_) {
            // Ignore signal emission errors during shell shutdown
        }
    }

    _watchWindow(win) {
        if (!win || this._windowSignals.has(win)) {
            return;
        }
        const titleId = win.connect('notify::title', () => {
            this._emitTitleChanged();
        });
        const unmanagedId = win.connect('unmanaged', () => {
            if (this._commsFloatingWin === win) {
                this._commsFloatingWin = null;
            }
            if (this._previousWin === win) {
                this._previousWin = null;
            }
            this._unwatchWindow(win);
            this._emitTitleChanged();
        });
        this._windowSignals.set(win, [titleId, unmanagedId]);
    }

    _unwatchWindow(win) {
        const ids = this._windowSignals.get(win);
        if (ids) {
            for (const id of ids) {
                try {
                    win.disconnect(id);
                } catch (_) {
                    // Window may already be disposed
                }
            }
            this._windowSignals.delete(win);
        }
    }

    _toggleComms(preferredClient) {
        const windows = global.get_window_actors()
            .map(a => a.meta_window)
            .filter(w => w !== null);

        const pref = (preferredClient || '').trim().toLowerCase();
        let commsWin = null;
        if (pref && pref !== 'auto') {
            commsWin = windows.find(w => {
                const cls = (w.get_wm_class() || '').toLowerCase();
                return !cls.includes('geforcenow-presence') && cls.includes(pref);
            }) || null;
        }
        if (!commsWin) {
            commsWin = windows.find(w => isCommsWindow(w, preferredClient)) || null;
        }
        if (!commsWin) {
            return 'not_found';
        }

        const gfnWin = windows.find(w => isGFNWindow(w)) || null;
        const focusedWin = global.display.focus_window;
        const now = global.get_current_time();

        if (focusedWin === commsWin) {
            if (this._commsFloatingWin === commsWin) {
                try {
                    commsWin.unmake_above();
                } catch (_) {
                    // Ignore if window state cannot be reverted
                }
                this._commsFloatingWin = null;
            }
            const returnWin = gfnWin || (this._previousWin && windows.includes(this._previousWin) ? this._previousWin : null);
            if (returnWin && returnWin !== commsWin) {
                returnWin.activate(now);
                return gfnWin && returnWin === gfnWin ? 'gfn' : 'previous';
            }
            commsWin.minimize();
            return 'hidden';
        }

        if (focusedWin && focusedWin !== commsWin) {
            this._previousWin = focusedWin;
        }

        try {
            const activeWs = global.workspace_manager.get_active_workspace();
            if (activeWs && commsWin.get_workspace() !== activeWs) {
                commsWin.change_workspace(activeWs);
            }
        } catch (_) {
            // Ignore workspace move errors
        }

        try {
            if (commsWin.minimized) {
                commsWin.unminimize();
            }
            commsWin.make_above();
            this._commsFloatingWin = commsWin;
        } catch (_) {
            // Ignore if compositor declines make_above
        }

        commsWin.activate(now);
        return 'comms';
    }

    _showOSD(label, iconName) {
        try {
            const icon = Gio.ThemedIcon.new(iconName || 'audio-input-microphone-symbolic');
            Main.osdWindowManager.show(-1, icon, label || '', null);
            return true;
        } catch (_) {
            return false;
        }
    }

    enable() {
        for (const actor of global.get_window_actors()) {
            this._watchWindow(actor.meta_window);
        }

        this._displayCreatedId = global.display.connect('window-created', (_display, win) => {
            this._watchWindow(win);
            this._emitTitleChanged();
        });

        this._dbusId = Gio.DBus.session.register_object(
            '/com/geforcenow/WindowTitles',
            Gio.DBusNodeInfo.new_for_xml(IFACE).interfaces[0],
            (connection, sender, path, ifaceName, methodName, params, invocation) => {
                if (methodName === 'GetGFNTitle') {
                    const gfnWindows = global.get_window_actors()
                        .map(a => a.meta_window)
                        .filter(w => {
                            const cls = (w.get_wm_class() || '').toLowerCase();
                            return cls.includes('geforce') || cls.includes('geforcenow');
                        });
                    const title = gfnWindows.length > 0 ? (gfnWindows[0].get_title() || '') : '';
                    invocation.return_value(new GLib.Variant('(s)', [title]));
                } else if (methodName === 'GetWindowTitles') {
                    const windows = global.get_window_actors()
                        .map(a => a.meta_window)
                        .filter(w => w !== null)
                        .map(w => ({
                            app_id: w.get_wm_class() || '',
                            title: w.get_title() || '',
                        }));
                    invocation.return_value(new GLib.Variant('(s)', [JSON.stringify(windows)]));
                } else if (methodName === 'ToggleComms') {
                    const [preferredClient] = params.deep_unpack();
                    const target = this._toggleComms(preferredClient);
                    invocation.return_value(new GLib.Variant('(s)', [target]));
                } else if (methodName === 'ShowOSD') {
                    const [label, iconName] = params.deep_unpack();
                    const ok = this._showOSD(label, iconName);
                    invocation.return_value(new GLib.Variant('(b)', [ok]));
                }
            },
            null,
            null
        );
    }

    disable() {
        if (this._commsFloatingWin) {
            try {
                this._commsFloatingWin.unmake_above();
            } catch (_) {
                // Window may already be disposed
            }
            this._commsFloatingWin = null;
        }
        this._previousWin = null;
        if (this._displayCreatedId) {
            global.display.disconnect(this._displayCreatedId);
            this._displayCreatedId = null;
        }
        for (const win of Array.from(this._windowSignals.keys())) {
            this._unwatchWindow(win);
        }
        if (this._dbusId) {
            Gio.DBus.session.unregister_object(this._dbusId);
            this._dbusId = null;
        }
    }
}
