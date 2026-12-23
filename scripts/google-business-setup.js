// Configuração local do OAuth para o servidor de avaliações.
// Execute com um arquivo JSON de cliente OAuth de aplicativo da Web ou para computador.
const fs = require('node:fs');
const http = require('node:http');
const crypto = require('node:crypto');
const readline = require('node:readline/promises');
const { parseEnv, saveEnv, mergeProfile, listCompanies, serverEnvPath } = require('./google-business-config');
const { WEB_LOCAL_REDIRECT_URI, defaultClientFile, findDownloadedClientFile, readClientDocument } = require('./google-business-client-file');
const { googleApiError } = require('./google-business-errors');

const scope = 'https://www.googleapis.com/auth/business.manage';

function randomValue() {
  return crypto.randomBytes(32).toString('base64url');
}

async function getAuthorizationCode(clientId, type) {
  const state = randomValue();
  const verifier = randomValue();
  const challenge = crypto.createHash('sha256').update(verifier).digest('base64url');
  let server;
  let timer;
  const result = new Promise((resolve, reject) => {
    server = http.createServer((req, res) => {
      const url = new URL(req.url, 'http://127.0.0.1');
      if (req.method !== 'GET' || url.pathname !== '/oauth/callback') {
        res.writeHead(404).end();
        return;
      }
      if (url.searchParams.get('state') !== state) {
        res.writeHead(400).end('Solicitação inválida.');
        return;
      }
      const code = url.searchParams.get('code');
      res.writeHead(code ? 200 : 400, { 'Content-Type': 'text/plain; charset=utf-8', 'Cache-Control': 'no-store' });
      res.end(code ? 'Autorização recebida. Volte ao terminal.' : 'Autorização cancelada.');
      clearTimeout(timer);
      server.close();
      if (code) resolve(code);
      else reject(new Error('Autorização cancelada.'));
    });
    server.on('error', reject);
  });
  result.catch(() => {});
  await new Promise((resolve, reject) => {
    server.once('error', error => reject(error.code === 'EADDRINUSE'
      ? new Error('A porta 8765 está em uso. Feche o processo que a utiliza e tente novamente.') : error));
    server.listen(type === 'web' ? 8765 : 0, '127.0.0.1', resolve);
  });
  const redirectUri = type === 'web' ? WEB_LOCAL_REDIRECT_URI
    : `http://127.0.0.1:${server.address().port}/oauth/callback`;
  const auth = new URL('https://accounts.google.com/o/oauth2/v2/auth');
  auth.search = new URLSearchParams({
    client_id: clientId, redirect_uri: redirectUri, response_type: 'code',
    scope, access_type: 'offline', prompt: 'consent', state,
    code_challenge: challenge, code_challenge_method: 'S256',
  }).toString();
  console.log('Abra este endereço e autorize com a conta que gerencia o Perfil da Empresa:');
  console.log(auth.href);
  timer = setTimeout(() => {
    server.close();
    // Fecha também conexões que ficaram abertas sem concluir o retorno.
    server.closeAllConnections?.();
  }, 5 * 60 * 1000);
  const timeout = new Promise((_, reject) => {
    const timeoutTimer = setTimeout(() => reject(new Error('Tempo de autorização esgotado.')), 5 * 60 * 1000);
    result.finally(() => clearTimeout(timeoutTimer)).catch(() => {});
  });
  const code = await Promise.race([result, timeout]);
  return { code, redirectUri, verifier };
}

async function googleGet(url, token) {
  const response = await fetch(url, {
    headers: { Authorization: `Bearer ${token}`, 'X-GOOG-API-FORMAT-VERSION': '2' },
    redirect: 'error', signal: AbortSignal.timeout(15000),
  });
  if (!response.ok) {
    const body = await response.json().catch(() => null);
    throw googleApiError(response.status, body, new URL(url).hostname);
  }
  return response.json();
}

async function listPages(base, field, token, params = {}) {
  const items = [];
  const seen = new Set();
  let pageToken = '';
  do {
    const url = new URL(base);
    url.search = new URLSearchParams({ ...params, ...(pageToken ? { pageToken } : {}) }).toString();
    const data = await googleGet(url, token);
    items.push(...(data[field] || []));
    pageToken = data.nextPageToken || '';
    if (pageToken && seen.has(pageToken)) throw new Error('Paginação Google inválida.');
    seen.add(pageToken);
  } while (pageToken);
  return items;
}

async function main() {
  const envFile = serverEnvPath();
  const localEnv = fs.existsSync(envFile) ? parseEnv(fs.readFileSync(envFile, 'utf8')) : {};
  const env = { ...localEnv, ...process.env };
  const privateFile = defaultClientFile();
  const filename = process.argv[2] || (fs.existsSync(privateFile) ? privateFile : null) ||
    findDownloadedClientFile({
      projectId: env.GOOGLE_BUSINESS_PROJECT_ID || 'ubnbeach',
      configuredClientId: env.GOOGLE_BUSINESS_CLIENT_ID || '',
      configured: !!env.GOOGLE_BUSINESS_REFRESH_TOKEN || !!env.GOOGLE_BUSINESS_CLIENT_SECRET,
    });
  if (!filename || !fs.existsSync(filename)) {
    throw new Error('Arquivo OAuth não encontrado. Informe o JSON ou execute npm run google:salvar-credencial.');
  }
  if (!process.stdin.isTTY || !process.stdout.isTTY) {
    throw new Error('Execute este assistente em um terminal interativo.');
  }
  const { client, type } = readClientDocument(JSON.parse(fs.readFileSync(filename, 'utf8')));
  if (type === 'web') {
    console.log('Cliente Web: adicione em URIs de redirecionamento autorizados no Google Cloud:');
    console.log(WEB_LOCAL_REDIRECT_URI);
  }
  const companies = await listCompanies(env);
  if (!companies.length) throw new Error('Nenhuma empresa cadastrada no banco.');
  let existing;
  try {
    existing = JSON.parse(env.GOOGLE_BUSINESS_PROFILES || '{}');
    if (!existing || typeof existing !== 'object' || Array.isArray(existing)) throw new Error();
  } catch {
    throw new Error('GOOGLE_BUSINESS_PROFILES existente é inválido. Confira a configuração antes de continuar.');
  }
  const { code, redirectUri, verifier } = await getAuthorizationCode(client.client_id, type);
  const response = await fetch('https://oauth2.googleapis.com/token', {
    method: 'POST',
    body: new URLSearchParams({
      client_id: client.client_id, client_secret: client.client_secret, code,
      code_verifier: verifier, redirect_uri: redirectUri, grant_type: 'authorization_code',
    }),
    redirect: 'error', signal: AbortSignal.timeout(15000),
  });
  if (!response.ok) throw new Error(`Falha ao trocar código OAuth (HTTP ${response.status}).`);
  const token = await response.json();
  if (!token.refresh_token || !token.access_token) {
    throw new Error('O Google não retornou refresh token. Confira o consentimento e tente novamente.');
  }
  const accounts = await listPages(
    'https://mybusinessaccountmanagement.googleapis.com/v1/accounts', 'accounts', token.access_token,
  );
  const profiles = [];
  for (const account of accounts) {
    if (!/^accounts\/[0-9]+$/.test(account.name || '')) continue;
    const locations = await listPages(
      `https://mybusinessbusinessinformation.googleapis.com/v1/${account.name}/locations`,
      'locations', token.access_token, { readMask: 'name,title,metadata' },
    );
    for (const location of locations) {
      if (!/^locations\/[0-9]+$/.test(location.name || '')) continue;
      profiles.push({
        nome: location.title || '',
        accountId: account.name.split('/')[1],
        locationId: location.name.split('/')[1],
        placeId: location.metadata?.placeId || '',
        reviewUrl: location.metadata?.newReviewUri || '',
        mapsUrl: location.metadata?.mapsUri || '',
      });
    }
  }
  if (!profiles.length) throw new Error('Nenhum perfil Google acessível por esta conta.');
  const terminal = readline.createInterface({ input: process.stdin, output: process.stdout });
  const safeName = name => String(name || 'Sem nome').replace(/[\x00-\x1f\x7f-\x9f]/g, ' ');
  async function choose(label, items, name) {
    console.log('\n' + label);
    items.forEach((item, index) => console.log((index + 1) + ' - ' + safeName(name(item))));
    const answer = (await terminal.question('Número (Enter para cancelar) ')).trim();
    if (!/^[0-9]+$/.test(answer) || Number(answer) < 1 || Number(answer) > items.length) {
      throw new Error('Configuração cancelada.');
    }
    return items[Number(answer) - 1];
  }
  try {
    const company = await choose('Selecione a empresa do site', companies, item => item.nome);
    const profile = await choose('Selecione o perfil correspondente no Google', profiles, item => item.nome);
    const mapped = mergeProfile(existing, profiles, company.id, profile);
    console.log('\nVínculo escolhido: ' + safeName(company.nome) + ' / ' + safeName(profile.nome));
    const answer = (await terminal.question('Salvar este vínculo em server/.env? Digite SIM ')).trim();
    if (answer !== 'SIM') throw new Error('Configuração cancelada.');
    saveEnv(envFile, {
      GOOGLE_BUSINESS_CLIENT_ID: client.client_id,
      GOOGLE_BUSINESS_CLIENT_SECRET: client.client_secret,
      GOOGLE_BUSINESS_REFRESH_TOKEN: token.refresh_token,
      GOOGLE_BUSINESS_PROFILES: JSON.stringify(mapped),
    });
    console.log('Configuração salva em server/.env. Reinicie o servidor.');
    if (Object.keys(process.env).some(key => key.startsWith('GOOGLE_BUSINESS_'))) {
      console.log('Atenção: variáveis GOOGLE_BUSINESS_* do ambiente prevalecem sobre o arquivo local.');
    }
    console.log('Para produção, configure as quatro variáveis GOOGLE_BUSINESS_* no EasyPanel.');
  } finally {
    terminal.close();
  }
}

main().catch((err) => {
  console.error(err.message);
  process.exitCode = 1;
});
