export type Operation = { name: string; service: string; kind: string; approval?: boolean };
export type Session = { profile: string; remaining: number; revoked: boolean; operations: Operation[] };
export type ErrorCode = "unavailable" | "denied" | "invalid" | "unsupported" | "cancelled";
export class SessionError extends Error {
  constructor(readonly code: ErrorCode) {
    super(code);
  }
}

export function session(raw: unknown): Session {
  const s = raw as Session;
  if (
    !s ||
    typeof s.profile !== "string" ||
    !s.profile ||
    !Number.isSafeInteger(s.remaining) ||
    typeof s.revoked !== "boolean" ||
    !Array.isArray(s.operations)
  )
    throw new SessionError("unsupported");
  if (s.revoked || s.remaining <= 0) throw new SessionError("denied");
  const operations = s.operations.map((op) => {
    if (
      !op ||
      ![op.name, op.service, op.kind].every((v) => typeof v === "string" && v.length > 0) ||
      (op.approval !== undefined && typeof op.approval !== "boolean")
    )
      throw new SessionError("unsupported");
    return { name: op.name, service: op.service, kind: op.kind, approval: op.approval === true };
  });
  return { profile: s.profile, remaining: s.remaining, revoked: s.revoked, operations };
}

export class Client {
  constructor(private readonly socket: string) {
    if (!socket.startsWith("/") || socket.includes("\0")) throw new SessionError("invalid");
  }
  private async request(
    body: { action: "session" } | { action: "invoke"; name: string },
    signal?: AbortSignal,
  ): Promise<unknown> {
    const timeout = AbortSignal.timeout(32000);
    try {
      if (signal?.aborted) throw new SessionError("cancelled");
      const response = await Bun.fetch("http://keyfold/", {
        unix: this.socket,
        method: "POST",
        headers: { "Content-Type": "application/json", "Accept-Encoding": "identity" },
        body: JSON.stringify(body),
        redirect: "manual",
        signal: signal ? AbortSignal.any([timeout, signal]) : timeout,
      });
      if (response.status !== 200) {
        await response.body?.cancel();
        throw new SessionError("denied");
      }
      if (!response.body) throw new SessionError("unsupported");
      const reader = response.body.getReader(),
        decoder = new TextDecoder();
      let data = "",
        size = 0;
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        size += value.length;
        if (size > 2 * 1024 * 1024) {
          await reader.cancel();
          throw new SessionError("unsupported");
        }
        data += decoder.decode(value, { stream: true });
      }
      try {
        return JSON.parse(data + decoder.decode());
      } catch {
        throw new SessionError("unsupported");
      }
    } catch (error) {
      if (signal?.aborted) throw new SessionError("cancelled");
      if (error instanceof SessionError) throw error;
      throw new SessionError("unavailable");
    }
  }
  async session(signal?: AbortSignal) {
    return session(await this.request({ action: "session" }, signal));
  }
  async invoke(name: string, signal?: AbortSignal) {
    if (!name || name.trim() !== name || new TextEncoder().encode(name).length > 256) throw new SessionError("invalid");
    return this.request({ action: "invoke", name }, signal);
  }
}
