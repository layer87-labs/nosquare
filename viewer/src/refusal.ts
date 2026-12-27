/** Something that keeps a building from being computed: the object it is about, if one is known, and the reason. */
export interface Refused {
  code: string;
  message: string;
  place: string;
}

/** An answer without a building. A server says in it what is wrong (RFC 9457); without that only its status is known. */
export class Refusal extends Error {
  problems: Refused[] = [];
  trace?: string;
  /** The building was found and cannot be computed: asking again does not help. */
  broken: boolean;

  constructor(status: number, statusText: string, body?: unknown) {
    const said = typeof body === 'object' && body !== null ? (body as Record<string, unknown>) : {};
    const text = (x: unknown) => (typeof x === 'string' ? x : '');
    super(text(said.detail) || `${status} ${statusText}`.trim());
    this.broken = status === 422;
    this.trace = text(said.trace_id) || undefined;
    if (Array.isArray(said.errors)) this.problems = said.errors.map((e) => ({ code: text(e?.code), message: text(e?.message), place: text(e?.place) })).filter((e) => e.message);
  }

  static async of(response: Response): Promise<Refusal> {
    return new Refusal(response.status, response.statusText, await response.json().catch(() => undefined));
  }
}
