const fs = require("node:fs");
const path = require("node:path");
const { chromium } = require(
  "/Users/xigemax/.cache/codex-runtimes/codex-primary-runtime/dependencies/node/node_modules/playwright",
);

const root = path.resolve(__dirname, "../..");
const output = path.join(__dirname, "signal-ledger-plate.png");
const shipped = path.join(
  root,
  "internal",
  "web",
  "static",
  "brand",
  "signal-ledger-plate.png",
);

const ticks = Array.from({ length: 37 }, (_, index) => {
  const angle = (-72 + index * 4) * (Math.PI / 180);
  const inner = index % 3 === 0 ? 408 : 424;
  const outer = 446;
  const x1 = 1510 + Math.cos(angle) * inner;
  const y1 = 682 + Math.sin(angle) * inner;
  const x2 = 1510 + Math.cos(angle) * outer;
  const y2 = 682 + Math.sin(angle) * outer;
  return `<path d="M${x1.toFixed(2)} ${y1.toFixed(2)}L${x2.toFixed(2)} ${y2.toFixed(2)}" />`;
}).join("");

const html = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <style>
    * { box-sizing: border-box; }
    html, body {
      width: 2400px;
      height: 1600px;
      margin: 0;
      overflow: hidden;
      background: #e8ede9;
    }
    body {
      position: relative;
    }
    .paper {
      position: absolute;
      inset: 0;
      background-color: #e8ede9;
      background-image:
        linear-gradient(90deg, rgb(26 50 42 / 0.018) 1px, transparent 1px),
        linear-gradient(rgb(26 50 42 / 0.018) 1px, transparent 1px);
      background-size: 120px 120px;
    }
    .field {
      position: absolute;
      inset: 0;
      background:
        linear-gradient(90deg, rgb(246 249 246 / 0.2), transparent 30%, transparent 70%, rgb(246 249 246 / 0.16)),
        linear-gradient(180deg, rgb(246 249 246 / 0.18), transparent 28%, transparent 74%, rgb(230 236 232 / 0.2));
    }
    svg {
      position: absolute;
      inset: 0;
      width: 2400px;
      height: 1600px;
    }
    .fine {
      fill: none;
      stroke: rgb(24 49 41 / 0.105);
      stroke-width: 1;
      vector-effect: non-scaling-stroke;
    }
    .quiet {
      fill: none;
      stroke: rgb(24 49 41 / 0.055);
      stroke-width: 1;
      vector-effect: non-scaling-stroke;
    }
    .teal {
      fill: none;
      stroke: rgb(26 125 112 / 0.16);
      stroke-width: 1.4;
      vector-effect: non-scaling-stroke;
    }
    .brass {
      fill: #bd8734;
    }
    .brass-ring {
      fill: none;
      stroke: rgb(189 135 52 / 0.34);
      stroke-width: 1.5;
      vector-effect: non-scaling-stroke;
    }
    .dash {
      stroke-dasharray: 2 13;
      stroke-linecap: round;
    }
    .segment {
      stroke-dasharray: 420 38 138 28 690 54;
      stroke-linecap: round;
    }
    .glass-edge {
      fill: rgb(248 251 248 / 0.08);
      stroke: rgb(255 255 255 / 0.26);
      stroke-width: 1;
      vector-effect: non-scaling-stroke;
    }
    .calibration {
      fill: none;
      stroke: rgb(24 49 41 / 0.14);
      stroke-width: 1;
      vector-effect: non-scaling-stroke;
    }
  </style>
</head>
<body>
  <div class="paper"></div>
  <div class="field"></div>
  <svg viewBox="0 0 2400 1600" aria-hidden="true">
    <g class="quiet">
      <path d="M168 168H2244M168 1432H2244M318 72V1528M2082 72V1528" />
      <path d="M318 388H2082M318 1218H2082M804 168V1432M1818 168V1432" />
    </g>

    <g class="fine">
      <circle cx="1510" cy="682" r="540" />
      <circle cx="1510" cy="682" r="444" />
      <circle cx="1510" cy="682" r="312" />
      <circle cx="1510" cy="682" r="154" />
      <path class="segment" d="M1018 318A620 620 0 0 1 2138 716" />
      <path class="segment" d="M2040 928A588 588 0 0 1 1218 1210" />
      <path class="dash" d="M1120 846A420 420 0 0 0 1898 770" />
    </g>

    <g class="teal">
      <path d="M754 958A890 890 0 0 1 2298 590" opacity="0.72" />
      <path d="M708 1280A1110 1110 0 0 1 2142 212" opacity="0.42" />
      <path d="M762 682H2258" opacity="0.46" />
    </g>

    <g class="fine">
      <path class="dash" d="M318 682H2258" />
      <path d="M1510 128V1458" />
      <path d="M978 682H2042" />
      <path d="M1510 348V1016" />
    </g>

    <g class="calibration">
      <path d="M1458 682H1562M1510 630V734" />
      <path d="M350 654V710M2064 654V710" />
      <path d="M280 410H364M280 954H364" />
      <path d="M2224 1136H2300M2224 1192H2300" />
    </g>

    <g class="fine">
      ${ticks}
    </g>

    <path class="glass-edge" d="M1744 274H2148L2248 374V1110H1744L1644 1010V374Z" />
    <path class="quiet" d="M1744 274V1110M1644 374H2248" />

    <g class="brass-ring">
      <circle cx="1510" cy="682" r="18" />
      <circle cx="1510" cy="682" r="42" opacity="0.48" />
    </g>
    <circle class="brass" cx="1510" cy="682" r="7" />
    <circle class="brass" cx="2258" cy="682" r="4.5" opacity="0.72" />
  </svg>
</body>
</html>`;

(async () => {
  const browser = await chromium.launch({
    headless: true,
    executablePath: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  });

  try {
    const page = await browser.newPage({
      viewport: { width: 2400, height: 1600 },
      deviceScaleFactor: 1,
    });
    await page.setContent(html, { waitUntil: "load" });
    await page.screenshot({ path: output });
    fs.copyFileSync(output, shipped);
    console.log(`Wrote ${output}`);
    console.log(`Wrote ${shipped}`);
  } finally {
    await browser.close();
  }
})().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
