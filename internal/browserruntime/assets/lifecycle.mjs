import { randomUUID } from "node:crypto";

// All opens/closes and activity transitions use this gate. Operation bodies do
// not hold it: concurrent MCP calls must be counted rather than serialized.
export class BrowserJobs {
  constructor({
    open,
    idleTimeoutMs,
    cancelTimeoutMs = 5000,
    event = () => {},
  }) {
    this.open = open;
    this.idleTimeoutMs = idleTimeoutMs;
    this.cancelTimeoutMs = cancelTimeoutMs;
    this.event = event;
    this.gate = Promise.resolve();
    this.job = null;
    this.stopped = false;
    this.expired = false;
  }
  locked(action) {
    const next = this.gate.then(action);
    this.gate = next.catch(() => {});
    return next;
  }
  async ensure(headed = false) {
    if (this.stopped) throw new Error("Browser runtime is shutting down");
    if (!this.job) {
      const job = {
        id: randomUUID(),
        headed,
        active: 0,
        timer: null,
        owner: null,
        closing: false,
      };
      job.owner = await this.open({ headed, jobId: job.id });
      this.job = job;
    }
    return this.job;
  }
  clearTimer(job) {
    clearTimeout(job.timer);
    job.timer = null;
  }
  schedule(job) {
    this.clearTimer(job);
    if (job.active || job.closing || this.job !== job || this.stopped) return;
    job.timer = setTimeout(() => {
      this.locked(async () => {
        if (this.job !== job || job.active || job.closing) return;
        this.expired = true;
        await this.close(job, "idle");
      }).catch(() => this.event("close_failed", { reason: "idle" }));
    }, this.idleTimeoutMs);
    job.timer.unref?.();
  }
  async close(job, reason) {
    if (!job || job.closing) return;
    job.closing = true;
    this.clearTimer(job);
    try {
      await job.owner.close(reason);
    } finally {
      if (this.job === job) this.job = null;
      this.event("closed", { jobId: job.id, reason });
    }
  }
  async start(headed = false) {
    return this.locked(async () => {
      if (this.job && (this.job.active || this.job.headed !== headed))
        throw new Error(
          "Finish the current browser job before starting another mode",
        );
      const job = await this.ensure(headed);
      this.schedule(job);
      return job.id;
    });
  }
  async run(operation, { signal } = {}) {
    if (signal?.aborted) throw new Error("Browser operation cancelled");
    const job = await this.locked(async () => {
      const current = await this.ensure();
      this.clearTimer(current);
      current.active++;
      return current;
    });
    let timeout;
    let abort;
    const cancelled = new Promise((_, reject) => {
      abort = () => {
        // Closing the owned browser interrupts real Playwright work. Retain the
        // old job's activity until its body unwinds; never decrement a new job.
        this.locked(() => this.close(job, "cancelled")).catch(() => {});
        timeout = setTimeout(
          () => reject(new Error("Browser operation cancelled")),
          this.cancelTimeoutMs,
        );
      };
      signal?.addEventListener("abort", abort, { once: true });
      if (signal?.aborted) abort();
    });
    this.event("operation_start", { jobId: job.id, inFlight: job.active });
    const started = Date.now();
    const body = Promise.resolve()
      .then(() => {
        if (signal?.aborted) throw new Error("Browser operation cancelled");
        return operation(job.owner);
      })
      .finally(() =>
        this.locked(() => {
          job.active--;
          this.event("operation_settle", {
            jobId: job.id,
            inFlight: job.active,
            durationMs: Date.now() - started,
          });
          this.schedule(job);
        }),
      );
    try {
      return await Promise.race([body, cancelled]);
    } finally {
      clearTimeout(timeout);
      signal?.removeEventListener("abort", abort);
    }
  }
  async finish(reason = "finished") {
    return this.locked(async () => {
      if (this.job?.active)
        throw new Error("Browser operations are still running");
      await this.close(this.job, reason);
    });
  }
  async renew() {
    return this.locked(() => {
      if (!this.job) throw new Error("No open browser job");
      this.schedule(this.job);
    });
  }
  async shutdown(reason = "shutdown") {
    this.stopped = true;
    return this.locked(() => this.close(this.job, reason));
  }
  consumeExpired() {
    const expired = this.expired;
    this.expired = false;
    return expired;
  }
}
