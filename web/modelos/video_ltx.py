# Vídeo com IA: LTX-Video 0.9.8 destilado (13B, 6 passos) pelo Wan2GP, numa GPU T4 do Kaggle.
# É o modelo de vídeo aberto mais rápido: ~2 s de vídeo a 30 fps em 832x480. Na T4 o Wan2GP usa fp16 e pesos em 8 bits.
# A 1ª vez inclui instalar e baixar o modelo (~15 GB). O LTX gosta de prompts longos e descritivos, em inglês.
# Os vídeos ficam em /kaggle/working (aparecem em "Arquivos gerados" para baixar).

PROMPTS = [
    "A breathtaking aurora borealis ripples across a starry night sky above snow-covered mountain peaks. Green and violet ribbons of light "
    "slowly wave and shimmer, reflecting softly on a frozen lake in the foreground. The camera slowly pans to the right. Cinematic, realistic, highly detailed.",
    "Ocean waves crash against dark coastal rocks at sunset. White foam bursts into the air and droplets sparkle in the warm golden light. "
    "The sky glows orange and pink. The camera is static, low to the water. Cinematic, realistic, slow motion, highly detailed.",
]
NEGATIVO = "worst quality, inconsistent motion, blurry, jittery, distorted, text, watermark"
QUADROS = 65          # LTX roda a 30 fps e usa 8n+1 quadros: 65 = ~2 s; 97 = ~3 s; 161 = ~5 s
PASSOS = 6            # o destilado foi feito para poucos passos (6 a 8)
RESOLUCAO = "832x480" # na T4 use 832x480 ou 480x832 (vertical)
SEMENTE = 42

# kaggolab: guardar /tmp/Wan2GP/ckpts
import json, os, subprocess, sys, time
from pathlib import Path

def sh(cmd):
    print("$", cmd, flush=True)
    subprocess.run(cmd, shell=True, check=True)

REPO, ENV = "/tmp/Wan2GP", "/tmp/wgp-env"
PY = f"{ENV}/bin/python"
t0 = time.time()

# 1) instalar (fora de /kaggle/working, para não virar "arquivo gerado")
if not os.path.exists(f"{REPO}/wgp.py"):  # a pasta pode já existir só com os modelos guardados (ckpts)
    sh(f"rm -rf /tmp/wgp-src && git clone -q --depth 1 https://github.com/deepbeepmeep/Wan2GP.git /tmp/wgp-src")
    sh(f"mkdir -p {REPO} && cp -an /tmp/wgp-src/. {REPO}/ && rm -rf /tmp/wgp-src")
sh("pip -q install uv")
if not os.path.exists(PY):
    sh(f"uv venv -q {ENV} --python 3.11")
sh(f"uv pip install -q --python {PY} torch==2.10.0 torchvision==0.25.0 torchaudio==2.10.0 --index-url https://download.pytorch.org/whl/cu130")
sh(f"cd {REPO} && uv pip install -q --python {PY} -r requirements.txt")
print(f"instalado em {(time.time()-t0)/60:.1f} min", flush=True)

# 2) um processo por GPU, cada um com seus prompts
GERAR = r'''
import json, os, shutil, sys, time
from pathlib import Path
os.chdir("/tmp/Wan2GP"); sys.path.insert(0, "/tmp/Wan2GP")
from shared.api import init
cfg = json.loads(sys.argv[1])
s = init(root=Path("/tmp/Wan2GP"), cli_args=["--profile", "4", "--attention", "sdpa"])
for i, p in cfg["itens"]:
    t = time.time()
    print(f"[GPU {cfg['gpu']}] video {i}: {p[:60]}...", flush=True)
    r = s.submit_task({"model_type": "ltxv_distilled", "prompt": p, "negative_prompt": cfg["neg"], "resolution": cfg["res"],
                       "video_length": cfg["quadros"], "num_inference_steps": cfg["passos"], "seed": cfg["seed"] + i}).result()
    if not r.success:
        for e in r.errors:
            print(f"[GPU {cfg['gpu']}] ERRO:", e.message, flush=True)
        continue
    mp4 = [f for f in r.generated_files if str(f).endswith(".mp4")][0]
    shutil.copy(mp4, f"/kaggle/working/video_{i}.mp4")
    print(f"[GPU {cfg['gpu']}] video_{i}.mp4 pronto em {(time.time()-t)/60:.1f} min", flush=True)
'''
Path("/tmp/gerar.py").write_text(GERAR)

ngpu = 1  # 13B: dois processos não cabem nos 29 GB de RAM da máquina; os vídeos saem um depois do outro na GPU 0
itens = list(enumerate(PROMPTS, 1))
procs = []
for g in range(min(ngpu, len(itens))):
    cfg = {"gpu": g, "itens": itens[g::ngpu], "neg": NEGATIVO, "res": RESOLUCAO, "quadros": QUADROS, "passos": PASSOS, "seed": SEMENTE}
    env = dict(os.environ, CUDA_VISIBLE_DEVICES=str(g))
    procs.append(subprocess.Popen([PY, "/tmp/gerar.py", json.dumps(cfg)], cwd=REPO, env=env))
    time.sleep(20)  # o 2º espera o 1º começar a baixar o modelo, para não baixarem juntos
falhas = sum(p.wait() != 0 for p in procs)

prontos = sorted(Path("/kaggle/working").glob("video_*.mp4"))
print(f"\n{len(prontos)} de {len(PROMPTS)} vídeo(s) prontos em {(time.time()-t0)/60:.1f} min no total:", flush=True)
for v in prontos:
    print(f"  {v.name}  {v.stat().st_size/1e6:.1f} MB")
if falhas or len(prontos) < len(PROMPTS):
    sys.exit(1)
