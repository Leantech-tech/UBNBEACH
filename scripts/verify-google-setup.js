const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { parseEnv, updateEnvText, saveEnv, mergeProfile } = require('./google-business-config');
const { WEB_LOCAL_REDIRECT_URI, clientDocument, saveClientFile, readClientDocument, findDownloadedClientFile } = require('./google-business-client-file');
const { googleApiError } = require('./google-business-errors');
const { isGooglePlacesKey } = require('./google-places-configure');

assert(isGooglePlacesKey('AIza' + 'A'.repeat(35)));
assert(!isGooglePlacesKey('client-secret'));
assert(!isGooglePlacesKey('AIza' + 'A'.repeat(20) + '\n' + 'A'.repeat(15)));

const accountService = 'mybusinessaccountmanagement.googleapis.com';
assert.match(googleApiError(403, { error: { details: [{ reason: 'SERVICE_DISABLED' }] } }, accountService).message,
  /My Business Account Management API.*desativada/);
assert.match(googleApiError(403, { error: { errors: [{ reason: 'insufficientPermissions' }] } }, accountService).message,
  /permissão do Perfil da Empresa/);
assert.match(googleApiError(403, { error: { status: 'RESOURCE_EXHAUSTED' } }, accountService).message, /cota/);
assert.match(googleApiError(403, null, accountService).message, /acesso negado/);
assert(!googleApiError(403, { error: { message: 'private-token' } }, accountService).message.includes('private-token'));

const company = '11111111-1111-1111-1111-111111111111';
const other = '22222222-2222-2222-2222-222222222222';
const profiles = [
  { accountId: '123', locationId: '456', reviewUrl: 'https://g.page/example' },
  { accountId: '123', locationId: '789' },
];
const existing = { [other]: { accountId: '123', locationId: '789' } };
const merged = mergeProfile(existing, profiles, company, profiles[0]);
assert.deepEqual(merged[other], existing[other]);
assert.deepEqual(merged[company], profiles[0]);
assert.equal(mergeProfile({}, profiles, company, { ...profiles[0], placeId: 'ChIJteste' })[company].placeId, 'ChIJteste');
assert.equal(mergeProfile({}, profiles, company, { ...profiles[0], placeId: '../invalido' })[company].placeId, undefined);
assert.throws(() => mergeProfile(existing, [profiles[0]], company, profiles[0]));
assert.throws(() => mergeProfile({}, profiles, 'empresa-invalida', profiles[0]));
assert.throws(() => updateEnvText('', { TOKEN: 'a\nb' }));

const original = '# Configuração\r\nDB_HOST=localhost\r\nTOKEN=old\r\nTOKEN=duplicate\r\n';
const updated = updateEnvText(original, { TOKEN: 'new', PROFILES: JSON.stringify(merged) });
assert.equal(parseEnv(updated).DB_HOST, 'localhost');
assert.equal(parseEnv(updated).TOKEN, 'new');
assert.equal(updated.match(/^TOKEN=/gm).length, 1);
assert.deepEqual(JSON.parse(parseEnv(updated).PROFILES), merged);
assert(updated.includes('\r\n'));

const directory = fs.mkdtempSync(path.join(os.tmpdir(), 'google-setup-test-'));
const filename = path.join(directory, '.env');
const clientFile = path.join(directory, 'client.json');
const oldDownload = path.join(directory, 'client_secret_old.json');
const newDownload = path.join(directory, 'client_secret_new.json');
const anotherDownload = path.join(directory, 'client_secret_another.json');
try {
  fs.writeFileSync(filename, original, 'utf8');
  saveEnv(filename, { TOKEN: 'new' });
  assert.equal(parseEnv(fs.readFileSync(filename, 'utf8')).TOKEN, 'new');
  assert.deepEqual(fs.readdirSync(directory), ['.env']);
  const document = clientDocument('123-abc.apps.googleusercontent.com', 'fake-test-secret');
  assert.equal(readClientDocument(document).type, 'installed');
  assert.equal(readClientDocument({ web: document.installed }).type, 'web');
  assert.throws(() => readClientDocument({ web: { client_id: '123' } }));
  assert.equal(new URL(WEB_LOCAL_REDIRECT_URI).hostname, '127.0.0.1');
  saveClientFile(document, clientFile);
  assert.deepEqual(JSON.parse(fs.readFileSync(clientFile, 'utf8')), document);
  assert.throws(() => saveClientFile(document, clientFile), { code: 'EEXIST' });
  assert.throws(() => clientDocument('invalid', 'fake-test-secret'));
  assert.throws(() => clientDocument('123-abc.apps.googleusercontent.com', 'bad'));
  const downloaded = (clientId, projectId = 'ubnbeach') => JSON.stringify({ installed: {
    client_id: clientId, client_secret: 'fake-test-secret', project_id: projectId,
  } });
  const search = { directory, configuredClientId: 'old' };
  fs.writeFileSync(oldDownload, downloaded('old'));
  assert.throws(() => findDownloadedClientFile(search), /cliente antigo/);
  fs.writeFileSync(newDownload, downloaded('new'));
  fs.writeFileSync(anotherDownload, downloaded('other', 'another-project'));
  assert.equal(findDownloadedClientFile(search), newDownload);
  fs.writeFileSync(newDownload, JSON.stringify({ web: {
    client_id: 'new', client_secret: 'fake-test-secret', project_id: 'ubnbeach',
  } }));
  assert.equal(findDownloadedClientFile(search), newDownload);
  fs.writeFileSync(anotherDownload, downloaded('another'));
  assert.throws(() => findDownloadedClientFile(search), /vários JSONs/);
  assert.equal(findDownloadedClientFile({ ...search, configured: true }), oldDownload);
} finally {
  for (const file of [clientFile, filename, oldDownload, newDownload, anotherDownload]) {
    if (fs.existsSync(file)) fs.unlinkSync(file);
  }
  fs.rmdirSync(directory);
}
console.log('Configuração Google validada.');
