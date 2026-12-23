const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const WEB_LOCAL_REDIRECT_URI = 'http://127.0.0.1:8765/oauth/callback';

function defaultClientFile() {
  const base = process.platform === 'win32' && process.env.LOCALAPPDATA
    ? process.env.LOCALAPPDATA
    : path.join(os.homedir(), '.config');
  return path.join(base, 'UBnBeach', 'google-oauth-client.json');
}

function clientDocument(clientId, secret) {
  const id = String(clientId || '').trim();
  const value = String(secret || '').trim();
  if (!/^[0-9]+-[A-Za-z0-9_-]+\.apps\.googleusercontent\.com$/.test(id) ||
      value.length < 10 || value.length > 512 || /\s/.test(value)) {
    throw new Error('ID ou segredo OAuth inválido.');
  }
  return {
    installed: {
      client_id: id,
      client_secret: value,
      auth_uri: 'https://accounts.google.com/o/oauth2/auth',
      token_uri: 'https://oauth2.googleapis.com/token',
      auth_provider_x509_cert_url: 'https://www.googleapis.com/oauth2/v1/certs',
      redirect_uris: ['http://localhost'],
    },
  };
}

function saveClientFile(document, filename = defaultClientFile()) {
  fs.mkdirSync(path.dirname(filename), { recursive: true, mode: 0o700 });
  fs.writeFileSync(filename, JSON.stringify(document, null, 2) + '\n', {
    encoding: 'utf8', mode: 0o600, flag: 'wx',
  });
  return filename;
}

function readClientDocument(document) {
  const type = document?.installed ? 'installed' : document?.web ? 'web' : '';
  const client = type && document[type];
  if (!client?.client_id || !client?.client_secret) {
    throw new Error('O JSON deve conter credenciais OAuth de aplicativo da Web ou para computador.');
  }
  return { type, client };
}

function findDownloadedClientFile({
  directory = path.join(os.homedir(), 'Downloads'),
  projectId = 'ubnbeach',
  configuredClientId = '',
  configured = false,
} = {}) {
  if (!fs.existsSync(directory)) return null;
  const candidates = new Map();
  let oldFound = false;
  for (const entry of fs.readdirSync(directory, { withFileTypes: true })) {
    if (!entry.isFile() || !/^client_secret.*\.json$/i.test(entry.name)) continue;
    const filename = path.join(directory, entry.name);
    let client;
    try {
      const document = JSON.parse(fs.readFileSync(filename, 'utf8'));
      client = document.installed || document.web;
    } catch { continue; }
    if (client?.project_id !== projectId || !client.client_id || !client.client_secret) continue;
    if (!configured && configuredClientId && client.client_id === configuredClientId) {
      oldFound = true;
      continue;
    }
    const previous = candidates.get(client.client_id);
    if (!previous || fs.statSync(filename).mtimeMs > fs.statSync(previous).mtimeMs) {
      candidates.set(client.client_id, filename);
    }
  }
  if (configured && candidates.has(configuredClientId)) return candidates.get(configuredClientId);
  if (candidates.size > 1) throw new Error('Há vários JSONs do projeto em Downloads. Informe o caminho do cliente novo no comando.');
  if (candidates.size === 1) return candidates.values().next().value;
  if (oldFound) throw new Error('O JSON em Downloads é do cliente antigo. Crie um novo cliente OAuth e baixe o JSON dele.');
  return null;
}

module.exports = { WEB_LOCAL_REDIRECT_URI, defaultClientFile, clientDocument, saveClientFile, readClientDocument, findDownloadedClientFile };
