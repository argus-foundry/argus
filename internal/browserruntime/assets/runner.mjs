export async function runScript(jobs, script, headed = false, signal) {
  try {
    await jobs.start(headed, { signal });
    return await jobs.run(
      (owner) =>
        script({ context: owner.context, browser: owner.browser, signal }),
      { signal },
    );
  } finally {
    await jobs.shutdown("script_complete");
  }
}

export function watchShutdown({ input, signals, shutdown }) {
  let closing = false;
  const close = (reason) => {
    if (closing) return;
    closing = true;
    Promise.resolve(shutdown(reason)).catch(() => {});
  };
  const end = () => close("transport_end");
  const signal = () => close("signal");
  input?.once("end", end);
  input?.once("close", end);
  for (const name of ["SIGINT", "SIGTERM", "SIGHUP"]) signals.on(name, signal);
  return () => {
    input?.off("end", end);
    input?.off("close", end);
    for (const name of ["SIGINT", "SIGTERM", "SIGHUP"])
      signals.off(name, signal);
  };
}
