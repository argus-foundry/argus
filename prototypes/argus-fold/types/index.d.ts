export type Run = { count: number; needs: number }
export type Open = { all: boolean; runs: Record<string, boolean> }

declare module 'claude-code' {
  interface PluginState {
    'argus-fold': {
      /** Keyed by the row's render requestId: the id of the run that folds it, '' for none. */
      row: StateFamily<string>
      /** Keyed by run id, which is the requestId of the row that draws the summary. */
      run: StateFamily<Run>
      open: Open
      full: boolean
    }
  }
}
