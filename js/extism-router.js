'use strict';

/**
 * Declarative zero-branch router for Cosmos-Star Extism JavaScript/TypeScript plugins.
 * Eliminates manual `if (action === ...)` chains and automatically provides `ping`
 * (with sdk_version/abi_version) and `_tools` MCP/Agent schema introspection.
 */
function createRouter(options) {
  const opts = options || {};
  const sdkVersion = opts.sdkVersion || '0.1.0';
  const abiVersion = typeof opts.abiVersion === 'number' ? opts.abiVersion : 1;
  const pluginId = opts.pluginId || '';
  const pluginVersion = opts.version || '0.1.0';
  const handlers = Object.create(null);
  const descriptors = [];

  const api = {
    tool(name, meta, handler) {
      if (!name || typeof handler !== 'function') {
        throw new TypeError('createRouter().tool(name, meta, handler) requires a name and handler function');
      }
      const m = meta || {};
      const schemaObj = m.inputSchema || m.input_schema || { type: 'object', properties: {} };
      const inputSchema = typeof schemaObj === 'string' ? schemaObj : JSON.stringify(schemaObj);
      const kind = m.kind || 'invoke';
      handlers[name] = handler;
      const idx = descriptors.findIndex((d) => d.name === name);
      const entry = {
        name,
        description: String(m.description || ''),
        input_schema: inputSchema,
        kind,
      };
      if (idx >= 0) {
        descriptors[idx] = entry;
      } else {
        descriptors.push(entry);
      }
      return api;
    },

    dispatch(rawInput) {
      const req = typeof rawInput === 'string'
        ? JSON.parse(rawInput || '{}')
        : (rawInput || {});
      const action = req.action || req.method || '';
      const params = req.params ?? req.payload ?? req.args ?? req;

      if (action === '_tools') {
        return descriptors.slice();
      }
      const fn = handlers[action];
      if (fn) {
        return fn(params, req);
      }
      if (action === 'ping') {
        return {
          status: 'ok',
          runtime: 'extism',
          plugin: pluginId,
          version: pluginVersion,
          sdk_version: sdkVersion,
          abi_version: abiVersion,
        };
      }
      return { status: 'error', error: `unknown action: ${action}` };
    },

    handle(hostObj) {
      const host = hostObj || (typeof Host !== 'undefined' ? Host : null);
      if (!host) {
        throw new Error('Extism Host global is not available');
      }
      try {
        const res = api.dispatch(host.inputString() || '{}');
        host.outputString(JSON.stringify(res));
      } catch (err) {
        host.outputString(JSON.stringify({
          status: 'error',
          error: err && err.message ? err.message : String(err),
        }));
      }
      return 0;
    },
  };

  return api;
}

if (typeof module !== 'undefined' && module.exports) {
  module.exports = { createRouter };
}
