import { randomUUID } from "node:crypto";

// All opens/closes and activity transitions use this gate. Operation bodies do
// not hold it: concurrent MCP calls must be counted rather than serialized.
export class BrowserJobs {
  constructor({
    open,
    idleTimeoutMs,
    cancelTimeoutMs = 5000,
    openTimeoutMs = 45000,
    event = () => {},
  }) {
    this.open = open;
    this.idleTimeoutMs = idleTimeoutMs;
    this.cancelTimeoutMs = cancelTimeoutMs;
    this.openTimeoutMs = openTimeoutMs;
    this.event = event;
    this.gate = Promise.resolve();
    this.job = null;
    this.stopped = false;
    this.expired = false;
    this.opening = null;
    this.openingCleanup = Promise.resolve();
    this.openingCleanupError = null;
  }
  locked(action) {
    const next = this.gate.then(action);
    this.gate = next.catch(() => {});
    return next;
  }
  async ensure(headed = false, signal) {
    if (this.stopped) throw new Error("Browser runtime is shutting down");
    if (!this.job) {
      if (this.opening)
        throw new Error("Previous browser opening is still closing");
      const job = {
        id: randomUUID(),
        headed,
        active: 0,
        timer: null,
        owner: null,
        closing: false,
      };
      const opening = {
        controller: new AbortController(),
        abandoned: false,
        reason: "cancelled",
      };
      this.opening = opening;
      let timer, rejectWait;
      const interrupted = new Promise((_, reject) => {
        rejectWait = reject;
      });
      opening.cancel = (reason, message) => {
        if (opening.abandoned) return;
        opening.abandoned = true;
        opening.reason = reason;
        opening.controller.abort();
        rejectWait(new Error(message));
      };
      const abort = () =>
        opening.cancel("cancelled", "Browser operation cancelled");
      signal?.addEventListener("abort", abort, { once: true });
      if (signal?.aborted) abort();
      timer = setTimeout(
        () => opening.cancel("deadline", "Browser opening deadline exceeded"),
        this.openTimeoutMs,
      );
      const closeLate = () =>
        (opening.closing ??= Promise.resolve()
          .then(() => opening.owner.close(opening.reason))
          .catch((error) => {
            this.stopped = true;
            this.openingCleanupError = error;
            this.event("close_failed", {
              jobId: job.id,
              reason: opening.reason,
              errorClass: "close",
            });
            throw error;
          }));
      const pending = Promise.resolve()
        .then(() => {
          if (opening.abandoned) throw new Error("Browser operation cancelled");
          return this.open({
            headed,
            jobId: job.id,
            signal: opening.controller.signal,
          });
        })
        .then(async (owner) => {
          opening.owner = owner;
          if (opening.abandoned || this.stopped) {
            await closeLate();
            throw new Error("Browser operation cancelled");
          }
          return owner;
        });
      // Keep the opening tracked until the underlying launch, including any
      // late-owner cleanup, settles. A timed-out promise must not allow a new
      // browser generation to race the old launch.
      this.openingCleanup = pending
        .catch(() => {})
        .finally(() => {
          if (this.opening === opening) this.opening = null;
        });
      try {
        job.owner = await Promise.race([pending, interrupted]);
        if (opening.abandoned || this.stopped) {
          await closeLate();
          throw new Error("Browser operation cancelled");
        }
      } finally {
        clearTimeout(timer);
        signal?.removeEventListener("abort", abort);
      }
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
      this.event("closed", { jobId: job.id, reason });
    } catch (error) {
      this.stopped = true;
      this.event("close_failed", {
        jobId: job.id,
        reason,
        errorClass: "close",
      });
      throw error;
    } finally {
      if (this.job === job) this.job = null;
    }
  }
  async start(headed = false, { signal } = {}) {
    return this.locked(async () => {
      if (signal?.aborted) throw new Error("Browser operation cancelled");
      if (this.job && (this.job.active || this.job.headed !== headed))
        throw new Error(
          "Finish the current browser job before starting another mode",
        );
      const job = await this.ensure(headed, signal);
      if (signal?.aborted) {
        await this.close(job, "cancelled");
        throw new Error("Browser operation cancelled");
      }
      this.schedule(job);
      return job.id;
    });
  }
  async run(operation, { signal, closeOnError = false } = {}) {
    if (signal?.aborted) throw new Error("Browser operation cancelled");
    const { job, expired } = await this.locked(async () => {
      const current = await this.ensure(false, signal);
      this.clearTimer(current);
      current.active++;
      return { job: current, expired: this.consumeExpired() };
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
        return operation(job.owner, { expired });
      })
      .catch(async (error) => {
        // A transport rejection can precede the upstream handler's unwind.
        // Close the captured job before settling activity, never a replacement
        // that another completed/cancelled operation may already have opened.
        if (closeOnError)
          await this.locked(() => this.close(job, "cancelled"));
        throw error;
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
    this.opening?.cancel(reason, "Browser runtime is shutting down");
    return this.locked(() => this.close(this.job, reason));
  }
  async waitForOpening(timeoutMs = 60000) {
    let timer;
    try {
      await Promise.race([
        this.openingCleanup,
        new Promise((_, reject) => {
          timer = setTimeout(
            () =>
              reject(new Error("Browser opening cleanup deadline exceeded")),
            timeoutMs,
          );
        }),
      ]);
      if (this.openingCleanupError)
        throw new Error("Browser opening cleanup failed");
    } finally {
      clearTimeout(timer);
    }
  }
  consumeExpired() {
    const expired = this.expired;
    this.expired = false;
    return expired;
  }
}
