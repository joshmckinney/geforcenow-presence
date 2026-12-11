import Gio from 'gi://Gio';
import GLib from 'gi://GLib';
import { Extension } from 'resource:///org/gnome/shell/extensions/extension.js';

const IFACE = `
<node>
  <interface name="com.geforcenow.WindowTitles">
    <method name="GetGFNTitle">
      <arg type="s" direction="out" name="title"/>
    </method>
    <method name="GetWindowTitles">
      <arg type="s" direction="out" name="windows_json"/>
    </method>
    <signal name="TitleChanged"/>
  </interface>
</node>`;

export default class WindowTitleServerExtension extends Extension {
    _dbusId = null;
    _displayCreatedId = null;
    _windowSignals = new Map();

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
                }
            },
            null,
            null
        );
    }

    disable() {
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
