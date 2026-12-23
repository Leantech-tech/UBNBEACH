const fs = require('node:fs');
const readline = require('node:readline/promises');
const { Writable } = require('node:stream');
const { parseEnv, serverEnvPath } = require('./google-business-config');
const { defaultClientFile, clientDocument, saveClientFile } = require('./google-business-client-file');

async function hiddenSecret() {
  const muted = new Writable({ write(_chunk, _encoding, done) { done(); } });
  muted.isTTY = true;
  muted.columns = process.stdout.columns || 80;
  const terminal = readline.createInterface({ input: process.stdin, output: muted, terminal: true });
  process.stdout.write('Cole o novo segredo OAuth e pressione Enter (entrada oculta) ');
  try {
    return await terminal.question('');
  } finally {
    terminal.close();
    muted.end();
    process.stdout.write('\n');
  }
}

async function main() {
  if (!process.stdin.isTTY || !process.stdout.isTTY) {
    throw new Error('Execute este comando em um terminal interativo.');
  }
  const filename = defaultClientFile();
  if (fs.existsSync(filename)) {
    throw new Error('Já existe uma credencial local em ' + filename + '. Nenhum arquivo foi alterado.');
  }
  const envFile = serverEnvPath();
  const local = fs.existsSync(envFile) ? parseEnv(fs.readFileSync(envFile, 'utf8')) : {};
  let id = process.env.GOOGLE_BUSINESS_CLIENT_ID || local.GOOGLE_BUSINESS_CLIENT_ID;
  if (!id) {
    const terminal = readline.createInterface({ input: process.stdin, output: process.stdout });
    try { id = await terminal.question('ID do cliente OAuth '); }
    finally { terminal.close(); }
  }
  const secret = await hiddenSecret();
  const document = clientDocument(id, secret);
  saveClientFile(document, filename);
  console.log('Credencial salva em ' + filename);
  console.log('Para conectar sua conta Google, execute npm run setup:google.');
}

if (require.main === module) {
  main().catch(error => {
    console.error(error.code === 'EEXIST' ? 'O arquivo já existe. Nenhum arquivo foi alterado.' : error.message);
    process.exitCode = 1;
  });
}
