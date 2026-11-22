export interface WebMCPTextContent {
  type: 'text';
  text: string;
}

export interface WebMCPExecuteResult {
  content: WebMCPTextContent[];
}

export interface WebMCPToolDefinition<TArgs = Record<string, unknown>> {
  name: string;
  description: string;
  inputSchema?: Record<string, unknown>;
  execute: (
    args: TArgs,
    client?: Record<string, unknown>,
  ) => Promise<WebMCPExecuteResult | unknown> | WebMCPExecuteResult | unknown;
}

export interface WebMCPRegisterOptions {
  signal?: AbortSignal;
}

export interface ModelContext {
  registerTool<TArgs = Record<string, unknown>>(
    def: WebMCPToolDefinition<TArgs>,
    options?: WebMCPRegisterOptions,
  ): void;
  unregisterTool?(name: string): void;
  provideContext?(ctx: { tools: WebMCPToolDefinition<any>[] }): void;
  clearContext?(): void;
  listTools?(): Array<Omit<WebMCPToolDefinition, 'execute'>>;
}

declare global {
  interface Navigator {
    readonly modelContext?: ModelContext;
  }
}

export {};
