import * as esbuild from 'esbuild';
import { cpSync, mkdirSync, readdirSync, readFileSync, writeFileSync, existsSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';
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
// The manual pane reads the user and developer documents from /manual.
// index.json lists each page once (path without .md) with its ja/en title.
const DOCS = process.env.DOCS_DIR || '../docs';
const manual = [];
const walk = dir => {
  for (const f of readdirSync(dir).sort()) {
    const p = join(dir, f);
    if (statSync(p).isDirectory()) { walk(p); continue; }
    if (!f.endsWith('.md') || f.endsWith('.en.md') || f.startsWith('demo-video')) continue;
    const rel = relative(DOCS, p).replace(/\.md$/, '');
    const title = file => (readFileSync(file, 'utf8').match(/^# (.+)$/m) || [, rel])[1].trim();
    const en = p.replace(/\.md$/, '.en.md');
    manual.push({ path: rel, group: rel.split('/').slice(0, -1).join('/'), ja: title(p), en: existsSync(en) ? title(en) : '' });
    mkdirSync(join('dist/manual', rel, '..'), { recursive: true });
    cpSync(p, join('dist/manual', rel + '.md'));
    if (existsSync(en)) cpSync(en, join('dist/manual', rel + '.en.md'));
  }
};
for (const d of ['user', 'developer']) walk(join(DOCS, d));
if (existsSync(join(DOCS, 'images'))) cpSync(join(DOCS, 'images'), 'dist/manual/images', { recursive: true });
writeFileSync('dist/manual/index.json', JSON.stringify(manual));
cpSync('node_modules/mermaid/dist/mermaid.min.js', 'dist/vendor/mermaid.min.js');
console.log(`UI built (${manual.length} manual pages)`);
