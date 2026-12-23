const path = require('node:path');
const sharp = require('sharp');

const images = path.join('assets', 'imagens');
const tasks = [
  sharp(path.join(images, 'Animacao', 'Imagem de início.jpg'))
    .webp({ quality: 68, effort: 6 }).toFile(path.join(images, 'Animacao', 'hero-poster.webp')),
  sharp(path.join(images, 'Logo', 'Logo-web.png'))
    .webp({ lossless: true, effort: 6 }).toFile(path.join(images, 'Logo', 'logo-web.webp')),
];

Promise.all(tasks)
  .then((results) => console.log('Imagens de abertura otimizadas:', results.map(({ size }) => Math.round(size / 1024) + ' KB').join(', ')))
  .catch((error) => {
    console.error('Não foi possível otimizar a imagem de abertura:', error.message);
    process.exitCode = 1;
  });
