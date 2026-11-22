export interface CosmosToolMeta {
  description: string;
  inputSchema?: Record<string, unknown> | string;
  input_schema?: Record<string, unknown> | string;
  kind?: 'invoke' | 'stream';
}

export interface CosmosToolDescriptor {
  name: string;
  description: string;
  input_schema: string;
  kind: 'invoke' | 'stream' | string;
}

export interface CosmosRouterOptions {
  pluginId?: string;
  version?: string;
  sdkVersion?: string;
  abiVersion?: number;
}

export type CosmosToolHandler<TParams = Record<string, unknown>, TResult = unknown> = (
  params: TParams,
  rawRequest: Record<string, unknown>,
) => TResult;

export interface CosmosRouter {
  tool<TParams = Record<string, unknown>, TResult = unknown>(
    name: string,
    meta: CosmosToolMeta,
    handler: CosmosToolHandler<TParams, TResult>,
  ): CosmosRouter;
  dispatch(rawInput: string | Record<string, unknown>): unknown;
  handle(hostObj?: { inputString(): string; outputString(s: string): void }): number;
}

export function createRouter(options?: CosmosRouterOptions): CosmosRouter;
