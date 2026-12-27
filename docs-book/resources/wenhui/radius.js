// Ordered 200 m results, rounded only after the service computed scores.
// Integer radii 1..200 were checked separately by probe.go.
(() => {
  const data = [
    ['全家', 16.182016, 1.053976, 3],
    ['可的', 12.925813, 1.016133, 3],
    ['文晖路 2', 8.722158, 0.892920, 2],
    ['文晖路 1', 18.342471, 0.779909, 2],
    ['租赁点', 43.281075, 0.568466, 3],
    ['招商银行', 57.390501, 0.536279, 3],
    ['校园', 179.304337, 0.378011, 3],
    ['302号', 144.131544, 0.109342, 1],
    ['348号', 144.322942, 0.108994, 1]
  ];
  const panel = document.querySelector('#comparison');
  const input = panel.querySelector('input');
  const buttons = panel.querySelectorAll('button');
  function draw() {
    const r = Number(input.value);
    const selected = data.filter(row => row[1] <= r);
    panel.querySelector('output').value = r + ' 米';
    buttons.forEach(b => b.setAttribute('aria-pressed', b.textContent === input.value));
    panel.querySelector('#bars').innerHTML = data.map(row => {
      const [name, d, score] = row;
      const active = d <= r;
      const color = row === selected[0] ? '#9f3828' : active ? '#286449' : '#bfb59b';
      const y = 55 + data.indexOf(row) * 33;
      return '<g transform="translate(0,' + y + ')" fill="' + (active ? '#302a20' : '#736954') + '">' +
        '<text x="4" y="5">' + name + '</text><text x="158" y="5" text-anchor="end">' + d.toFixed(2) + '</text>' +
        '<rect x="179" y="-6" height="12" width="' + (200 * score) + '" fill="' + color + '"/>' +
        '<text x="490" y="5" text-anchor="end">' + score.toFixed(4) + '</text></g>';
    }).join('');
    panel.querySelector('.reading').textContent = selected.length
      ? selected.length + ' 个实体入选，首项为' + selected[0][0] + '，等级 ' + selected[0][3] + '。'
      : '没有实体入选，回退到拱墅区，等级 1。';
  }
  buttons.forEach(b => b.addEventListener('click', () => {
    input.value = b.textContent;
    draw();
  }));
  input.addEventListener('input', draw);
  draw();
})();
