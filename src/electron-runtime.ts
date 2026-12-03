// Build-only substitute for mygo-runtime. The generated typed bindings remain
// identical for the two desktop hosts.
declare global {
  interface Window {
    vibedeckElectron: {
      invoke(method: string, args: unknown[]): Promise<string>;
      onProgress(listener: (payload: unknown) => void): () => void;
      onExitRequest(listener: (request: number) => void): () => void;
      enableExitGuard(): Promise<boolean>;
      resolveExit(request: number, allow: boolean): Promise<boolean>;
    };
  }
}

export function bind<Args extends unknown[], Result>(
  method: string,
  encode: (...args: Args) => unknown[],
): (...args: Args) => Promise<Result> {
  return async (...args) => {
    const bridge = window.vibedeckElectron;
    if (method === "Service.EnableExitGuard") return (await bridge.enableExitGuard()) as Result;
    if (method === "Service.ResolveExit") {
      const [request, allow] = encode(...args);
      if (typeof request !== "number" || typeof allow !== "boolean") return false as Result;
      return (await bridge.resolveExit(request, allow)) as Result;
    }
    const raw = await bridge.invoke(method, encode(...args));
    const value: unknown = JSON.parse(raw);
    return value as Result;
  };
}

export function event<Payload>(name: string): { on(listener: (payload: Payload) => void): () => void } {
  return {
    on(listener) {
      if (name === "desktop:exit-requested") {
        return window.vibedeckElectron.onExitRequest((value) => listener(value as Payload));
      }
      if (name !== "sync:progress") throw new Error("Unknown VibeDeck event");
      return window.vibedeckElectron.onProgress((value) => listener(value as Payload));
    },
  };
}
