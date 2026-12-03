'use strict';

// Sandboxed preload deliberately uses only Electron's preload-safe module.
const { contextBridge, ipcRenderer } = require('electron');
const IPC_INVOKE = 'vibedeck:invoke';
const IPC_PROGRESS = 'vibedeck:progress';
const IPC_ENABLE_EXIT_GUARD = 'vibedeck:enable-exit-guard';
const IPC_RESOLVE_EXIT = 'vibedeck:resolve-exit';
const IPC_EXIT_REQUEST = 'vibedeck:exit-request';

if (process.isMainFrame) {
  contextBridge.exposeInMainWorld('vibedeckElectron', {
    invoke(method, args) {
      return ipcRenderer.invoke(IPC_INVOKE, method, args);
    },
    onProgress(listener) {
      if (typeof listener !== 'function') throw new TypeError('A progress listener is required');
      const callback = (_event, progress) => listener(progress);
      ipcRenderer.on(IPC_PROGRESS, callback);
      return () => ipcRenderer.removeListener(IPC_PROGRESS, callback);
    },
    onExitRequest(listener) {
      if (typeof listener !== 'function') throw new TypeError('An exit listener is required');
      const callback = (_event, request) => {
        if (Number.isSafeInteger(request) && request > 0) listener(request);
      };
      ipcRenderer.on(IPC_EXIT_REQUEST, callback);
      return () => ipcRenderer.removeListener(IPC_EXIT_REQUEST, callback);
    },
    enableExitGuard() {
      return ipcRenderer.invoke(IPC_ENABLE_EXIT_GUARD);
    },
    resolveExit(request, allow) {
      return ipcRenderer.invoke(IPC_RESOLVE_EXIT, { request, allow });
    },
  });
}
