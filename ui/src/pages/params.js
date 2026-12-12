// Parameter form generated from the Application Description "configuration"
// (sections + schema). Client-side validation mirrors the WFM's validation.
import { html, nothing } from 'lit';
import { tr } from '../i18n.js';

export function schemaFor(desc, param) {
  for (const sec of desc.configuration?.sections || []) {
    for (const st of sec.settings || []) {
      if (st.parameter === param) return { setting: st, schema: (desc.configuration.schema || []).find(s => s.name === st.schema) };
    }
  }
  return {};
}

export function initialValues(desc, existing = {}) {
  const v = {};
  for (const [name, p] of Object.entries(desc.parameters || {})) {
    if (existing[name] !== undefined) v[name] = existing[name];
    else if (p.value !== undefined && p.value !== null) v[name] = p.value;
    else v[name] = '';
  }
  return v;
}

const isEmpty = v => v === undefined || v === null || v === '' || (Array.isArray(v) && v.length === 0);

export function validate(schema, v) {
  if (!schema) return null;
  if (isEmpty(v)) return schema.allowEmpty ? null : tr('入力が必要です', 'A value is required');
  const dt = schema.dataType;
  const vals = Array.isArray(v) ? v : [v];
  for (const x of vals) {
    if (dt.includes('integer')) { if (!/^-?\d+$/.test(String(x))) return tr('整数で入力してください', 'Must be an integer'); }
    if (dt.includes('double')) { if (isNaN(Number(x))) return tr('数値で入力してください', 'Must be a number'); }
    if (dt.includes('boolean') && typeof x !== 'boolean' && !['true', 'false'].includes(String(x))) return tr('オン（true）かオフ（false）を選んでください', 'Must be true or false');
    if (schema.options?.length && !schema.options.map(String).includes(String(x))) return tr('選択肢から選んでください', 'Must be one of the allowed options');
    if (dt === 'string' || dt === 'array[string]') {
      const s = String(x);
      if (schema.minLength != null && s.length < schema.minLength) return tr(`${schema.minLength} 文字以上必要です`, `At least ${schema.minLength} characters`);
      if (schema.maxLength != null && s.length > schema.maxLength) return tr(`${schema.maxLength} 文字以内にしてください`, `At most ${schema.maxLength} characters`);
      if (schema.regexMatch) { try { if (!new RegExp(schema.regexMatch).test(s)) return tr(`形式 ${schema.regexMatch} に一致しません`, `Must match ${schema.regexMatch}`); } catch { /* ignore */ } }
    }
    if (dt.includes('integer') || dt.includes('double')) {
      const n = Number(x);
      if (schema.minValue != null && n < schema.minValue) return tr(`${schema.minValue} 以上にしてください`, `Must be ≥ ${schema.minValue}`);
      if (schema.maxValue != null && n > schema.maxValue) return tr(`${schema.maxValue} 以下にしてください`, `Must be ≤ ${schema.maxValue}`);
      const prec = (String(x).split('.')[1] || '').length;
      if (schema.maxPrecision != null && prec > schema.maxPrecision) return tr(`小数点以下は ${schema.maxPrecision} 桁までです`, `At most ${schema.maxPrecision} decimal place(s)`);
      if (schema.minPrecision != null && prec < schema.minPrecision) return tr(`小数点以下は ${schema.minPrecision} 桁以上必要です`, `At least ${schema.minPrecision} decimal place(s)`);
    }
  }
  return null;
}

export function validateAll(desc, values) {
  const errs = {};
  for (const name of Object.keys(desc.parameters || {})) {
    const { schema } = schemaFor(desc, name);
    const e = validate(schema, values[name]);
    if (e) errs[name] = e;
  }
  return errs;
}

export function ruleText(s) {
  if (!s) return '';
  const r = [s.dataType];
  if (s.minLength != null) r.push(tr(`${s.minLength}文字以上`, `min length ${s.minLength}`));
  if (s.maxLength != null) r.push(tr(`${s.maxLength}文字以内`, `max length ${s.maxLength}`));
  if (s.minValue != null) r.push(`≥ ${s.minValue}`);
  if (s.maxValue != null) r.push(`≤ ${s.maxValue}`);
  if (s.maxPrecision != null) r.push(tr(`小数${s.maxPrecision}桁まで`, `≤ ${s.maxPrecision} decimals`));
  if (s.regexMatch) r.push(`/${s.regexMatch}/`);
  if (s.allowEmpty) r.push(tr('任意', 'optional'));
  return r.join(' · ');
}

// paramForm(desc, values, errors, onChange, {lockImmutable})
export function paramForm(desc, values, errors, onChange, opts = {}) {
  const sections = desc.configuration?.sections || [];
  if (!sections.length) return html`<p class="muted">${tr('このアプリには、利用者が設定する項目はありません。', 'This application defines no user-configurable parameters.')}</p>`;
  return html`${sections.map(sec => html`<fieldset><legend>${sec.name}</legend>
    ${sec.settings.map(st => {
      const schema = (desc.configuration.schema || []).find(s => s.name === st.schema) || {};
      const name = st.parameter;
      const v = values[name];
      const locked = opts.lockImmutable && st.immutable;
      const err = errors[name];
      const set = val => onChange(name, val);
      let input;
      if (schema.options?.length && (schema.multiselect || schema.dataType?.startsWith('array'))) {
        const cur = Array.isArray(v) ? v.map(String) : (isEmpty(v) ? [] : [String(v)]);
        input = html`<div class="chips" role="group">${schema.options.map(o => html`<label class="chip ${cur.includes(String(o)) ? 'on' : ''}">
          <input type="checkbox" ?disabled=${locked} .checked=${cur.includes(String(o))}
            @change=${e => set(e.target.checked ? [...cur, String(o)] : cur.filter(x => x !== String(o)))}>${cur.includes(String(o)) ? '✓ ' : ''}${o}</label>`)}</div>`;
      } else if (schema.options?.length && schema.options.length <= 4) {
        input = html`<div class="chips" role="radiogroup">${schema.allowEmpty ? html`<label class="chip ${isEmpty(v) ? 'on' : ''}"><input type="radio" name=${'r-' + name} ?disabled=${locked} @change=${() => set('')}>${tr('なし', 'none')}</label>` : nothing}
          ${schema.options.map(o => html`<label class="chip ${String(v) === String(o) ? 'on' : ''}"><input type="radio" name=${'r-' + name} ?disabled=${locked}
            .checked=${String(v) === String(o)} @change=${() => set(String(o))}>${o}</label>`)}</div>`;
      } else if (schema.options?.length) {
        input = html`<select ?disabled=${locked} @change=${e => set(e.target.value)}>
          ${schema.allowEmpty ? html`<option value="" ?selected=${isEmpty(v)}>— ${tr('なし', 'none')} —</option>` : nothing}
          ${schema.options.map(o => html`<option .value=${String(o)} ?selected=${String(v) === String(o)}>${o}</option>`)}</select>`;
      } else if (schema.dataType === 'boolean') {
        const on = v === true || v === 'true';
        input = html`<div class="row"><rh-switch id=${'sw-' + name} ?checked=${on} ?disabled=${locked} @change=${e => set(e.target.checked)}></rh-switch>
          <label for=${'sw-' + name}>${on ? tr('有効', 'Enabled') : tr('無効', 'Disabled')}</label></div>`;
      } else if (schema.dataType === 'integer' || schema.dataType === 'double') {
        input = html`<input type="number" step=${schema.dataType === 'integer' ? '1' : 'any'} .value=${v ?? ''} ?disabled=${locked} style="max-width:240px"
          min=${schema.minValue ?? nothing} max=${schema.maxValue ?? nothing} @input=${e => set(e.target.value === '' ? '' : e.target.value)}>`;
      } else {
        input = html`<input type="text" .value=${v ?? ''} ?disabled=${locked} maxlength=${schema.maxLength ?? nothing} @input=${e => set(e.target.value)}>`;
      }
      return html`<label class="field ${err ? 'invalid' : ''}">
        <span class="lbl ${schema.allowEmpty ? '' : 'req'}">${st.name} ${st.immutable ? html`<rh-tag color="orange" variant="outline" compact title=${tr('インストール後は変更できない項目です（immutable）', 'Cannot change after installation')}>immutable</rh-tag>` : nothing}</span>
        ${input}
        <span class="help">${st.description || ''} <span class="mono tiny muted">[${name}: ${ruleText(schema)}]</span>${locked ? html` — <b>${tr('インストール後は変更できない項目のため、編集できません', 'locked: immutable after installation')}</b>` : nothing}</span>
        ${err ? html`<span class="err"><rh-icon set="ui" icon="error-fill"></rh-icon>${err}</span>` : nothing}
      </label>`;
    })}
  </fieldset>`)}`;
}

// coerce values to the schema type before sending
export function coerce(desc, values) {
  const out = {};
  for (const [name, v] of Object.entries(values)) {
    const { schema } = schemaFor(desc, name);
    if (!schema) continue;
    if (isEmpty(v)) { out[name] = ''; continue; }
    if (schema.dataType === 'integer') out[name] = parseInt(v, 10);
    else if (schema.dataType === 'double') out[name] = Number(v);
    else if (schema.dataType === 'boolean') out[name] = v === true || v === 'true';
    else out[name] = v;
  }
  return out;
}
