const fs = require('node:fs');
const crypto = require('node:crypto');
const path = require('node:path');

const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const numericId = /^[0-9]{1,30}$/;

function parseEnv(text) {
  const values = {};
  for (const line of text.split(/\r?\n/)) {
    const match = line.match(/^\s*([A-Z_][A-Z0-9_]*)\s*=\s*(.*)$/);
    if (match) values[match[1]] = match[2].trim().replace(/^["']|["']$/g, '');
  }
  return values;
}

function updateEnvText(text, values) {
  const newline = text.includes('\r\n') ? '\r\n' : '\n';
  const lines = text.split(/\r?\n/);
  if (lines.at(-1) === '') lines.pop();
  const pending = new Set(Object.keys(values));
  const result = [];
  for (const line of lines) {
    const key = line.match(/^\s*([A-Z_][A-Z0-9_]*)\s*=/)?.[1];
    if (!key || !Object.hasOwn(values, key)) result.push(line);
    else if (pending.delete(key)) result.push(key + '=' + values[key]);
  }
  for (const key of pending) result.push(key + '=' + values[key]);
  for (const value of Object.values(values)) {
    if (typeof value !== 'string' || /[\r\n]/.test(value)) throw new Error('Valor de configuração inválido.');
  }
  return result.join(newline) + newline;
}

function saveEnv(filename, values) {
  const original = fs.existsSync(filename) ? fs.readFileSync(filename, 'utf8') : '';
  const updated = updateEnvText(original, values);
  const temporary = filename + '.' + crypto.randomBytes(12).toString('hex') + '.tmp';
  try {
    fs.writeFileSync(temporary, updated, { encoding: 'utf8', mode: 0o600, flag: 'wx' });
    fs.renameSync(temporary, filename);
  } finally {
    if (fs.existsSync(temporary)) fs.unlinkSync(temporary);
  }
}

function mergeProfile(existing, profiles, companyId, selected) {
  if (!uuid.test(companyId) || !numericId.test(selected.accountId) || !numericId.test(selected.locationId)) {
    throw new Error('Empresa ou perfil inválido.');
  }
  const available = new Set(profiles.map(p => p.accountId + '/' + p.locationId));
  const merged = {};
  for (const [id, profile] of Object.entries(existing)) {
    if (!uuid.test(id) || !profile || !available.has(profile.accountId + '/' + profile.locationId)) {
      throw new Error('Uma associação existente não está acessível com esta conta Google. Confira a conta antes de continuar.');
    }
    merged[id.toLowerCase()] = profile;
  }
  merged[companyId.toLowerCase()] = {
    accountId: selected.accountId,
    locationId: selected.locationId,
    ...(selected.placeId && /^[A-Za-z0-9_-]{1,512}$/.test(selected.placeId) ? { placeId: selected.placeId } : {}),
    ...(selected.reviewUrl ? { reviewUrl: selected.reviewUrl } : {}),
    ...(selected.mapsUrl ? { mapsUrl: selected.mapsUrl } : {}),
  };
  return merged;
}

async function listCompanies(env) {
  const selectedId = String(env.GOOGLE_BUSINESS_COMPANY_ID || '').trim();
  if (selectedId) {
    if (!uuid.test(selectedId)) throw new Error('GOOGLE_BUSINESS_COMPANY_ID invalido.');
    const name = String(env.GOOGLE_BUSINESS_COMPANY_NAME || 'Empresa vinculada').trim();
    return [{ id: selectedId, nome: name || 'Empresa vinculada' }];
  }
  const { Client } = require('pg');
  if (!env.DB_HOST || !env.DB_PORT || !env.DB_NAME || !env.DB_USER) {
    throw new Error('Configure as variáveis DB do servidor antes de associar a empresa.');
  }
  const client = new Client({
    host: env.DB_HOST, port: Number(env.DB_PORT), database: env.DB_NAME,
    user: env.DB_USER, password: env.DB_PASSWORD, ssl: false, connectionTimeoutMillis: 5000,
  });
  try {
    await client.connect();
    await client.query('BEGIN READ ONLY');
    const result = await client.query(
      "SELECT id::text, coalesce(nullif(nome_fantasia, ''), razao_social, '') AS nome FROM empresas ORDER BY nome, id"
    );
    await client.query('ROLLBACK');
    return result.rows;
  } catch {
    throw new Error('Não foi possível consultar as empresas no banco. Confira a conexão do servidor.');
  } finally {
    await client.end().catch(() => {});
  }
}

function serverEnvPath() {
  return path.resolve(__dirname, '../server/.env');
}

module.exports = { parseEnv, updateEnvText, saveEnv, mergeProfile, listCompanies, serverEnvPath };
