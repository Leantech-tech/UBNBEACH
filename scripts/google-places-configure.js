const readline = require('node:readline');
const { Writable } = require('node:stream');
const { saveEnv, serverEnvPath } = require('./google-business-config');

function isGooglePlacesKey(value) {
  return /^AIza[A-Za-z0-9_-]{30,60}$/.test(value);
}

function main() {
  if (!process.stdin.isTTY || !process.stdout.isTTY) {
    console.error('Execute este comando em um terminal interativo.');
    process.exitCode = 1;
    return;
  }

  // O terminal usa modo de entrada sem eco. Não envie a chave para logs.
  const mutedOutput = new Writable({
    write(_chunk, _encoding, done) { done(); },
  });
  const input = readline.createInterface({
    input: process.stdin, output: mutedOutput, terminal: true,
  });
  input.on('SIGINT', () => {
    input.close();
    process.stdout.write('\nCancelado.\n');
    process.exitCode = 130;
  });
  process.stdout.write('Cole a chave da Places API (não será exibida): ');
  input.question('', (answer) => {
    const key = answer.trim();
    input.close();
    process.stdout.write('\n');
    if (!isGooglePlacesKey(key)) {
      console.error('Formato de chave inválido. Nenhuma alteração foi salva.');
      process.exitCode = 1;
      return;
    }
    try {
      saveEnv(serverEnvPath(), { GOOGLE_PLACES_API_KEY: key });
      console.log('Chave salva em server/.env. Reinicie o servidor local.');
    } catch {
      console.error('Não foi possível salvar a configuração em server/.env.');
      process.exitCode = 1;
    }
  });
}

if (require.main === module) main();
module.exports = { isGooglePlacesKey };
