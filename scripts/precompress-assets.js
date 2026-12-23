const fs = require('node:fs');
const zlib = require('node:zlib');

for (const file of ['assets/js/bundle.js', 'assets/css/styles.min.css']) {
  const source = fs.readFileSync(file);
  const compressed = zlib.gzipSync(source, { level: zlib.constants.Z_BEST_COMPRESSION });
  fs.writeFileSync(`${file}.gz`, compressed);
  console.log(`${file}: ${source.length} -> ${compressed.length} bytes gzip`);
}
