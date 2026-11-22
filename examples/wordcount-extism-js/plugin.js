const { createRouter } = require('../../js/extism-router');

const router = createRouter({
  pluginId: 'ext.user.wordcount',
  version: '0.1.0',
}).tool(
  'wordcount',
  {
    description: 'Count characters, words, and estimated reading minutes',
    inputSchema: {
      type: 'object',
      properties: { text: { type: 'string', description: 'Text to analyze' } },
      required: ['text'],
    },
  },
  (params) => {
    const text = String(params.text || '');
    const chars = Array.from(text).length;
    const words = text.trim() ? text.trim().split(/\s+/).length : 0;
    const minutes = Math.max(1, Math.ceil(chars / 300));
    return {
      chars,
      words,
      minutes,
      ui_hint: {
        template: 'metric',
        title: 'Word Count',
        metrics: [
          { key: 'chars', label: 'Chars', value: String(chars) },
          { key: 'minutes', label: 'Read Time', value: `${minutes}m` },
        ],
      },
    };
  },
);

export function cosmos_handle() {
  return router.handle();
}
