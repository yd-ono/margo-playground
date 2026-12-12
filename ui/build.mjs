import * as esbuild from 'esbuild';
import { cpSync, mkdirSync, readdirSync } from 'node:fs';
mkdirSync('dist', { recursive: true });
await esbuild.build({
  entryPoints: ['src/app.js'], bundle: true, format: 'esm', minify: true, sourcemap: false,
  outfile: 'dist/app.js', target: 'es2022', logLevel: 'warning',
  loader: { '.css': 'text' },
});
cpSync('src/index.html', 'dist/index.html');
cpSync('src/styles.css', 'dist/styles.css');
cpSync('src/favicon.svg', 'dist/favicon.svg');
// RHDS icon modules are resolved at runtime from /icons/<set>/<name>.js
for (const set of ['ui', 'standard', 'microns', 'social']) {
  mkdirSync(`dist/icons/${set}`, { recursive: true });
  for (const f of readdirSync(`node_modules/@rhds/icons/${set}`)) if (f.endsWith('.js')) cpSync(`node_modules/@rhds/icons/${set}/${f}`, `dist/icons/${set}/${f}`);
}
cpSync('node_modules/@rhds/tokens/css/global.css', 'dist/vendor/rhds-global.css');
cpSync('node_modules/@rhds/tokens/css/default-theme.css', 'dist/vendor/rhds-default-theme.css');
cpSync('node_modules/@rhds/elements/elements/rh-table/rh-table-lightdom.css', 'dist/vendor/rh-table-lightdom.css');
for (const f of ['red-hat-display', 'noto-sans-jp', 'red-hat-mono']) cpSync(`node_modules/@fontsource/${f}`, `dist/vendor/fonts/${f}`, { recursive: true });
console.log('UI built');
