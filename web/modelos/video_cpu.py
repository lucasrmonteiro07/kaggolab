# Vídeo rápido: AnimateDiff-Lightning (4 passos) sobre um modelo realista do Stable Diffusion 1.5.
# Na CPU do Kaggle (sem fila e sem cota) leva uns 15 a 25 min por vídeo de ~2 s; numa GPU, menos de 1 min.
# É também o "modelo menor" que o plano B usa quando a fila de GPU trava.
# Prompts em inglês dão resultado melhor. Os vídeos ficam em /kaggle/working (aparecem em "Arquivos gerados").

PROMPTS = [
    "aurora borealis dancing over snowy mountains at night, stars, cinematic, slow motion, highly detailed",
]
QUADROS = 16          # 16 quadros a 8 fps = 2 s
LARGURA, ALTURA = 512, 320
PASSOS = 4            # o Lightning foi treinado para 1, 2, 4 ou 8 passos
SEMENTE = 42

import os, subprocess, sys, time
t0 = time.time()
subprocess.run([sys.executable, "-m", "pip", "install", "-q", "-U", "diffusers", "transformers", "accelerate",
                "safetensors", "huggingface_hub", "imageio", "imageio-ffmpeg"], check=True)

import torch
from diffusers import AnimateDiffPipeline, MotionAdapter, EulerDiscreteScheduler
from diffusers.utils import export_to_video
from huggingface_hub import hf_hub_download
from safetensors.torch import load_file

torch.set_num_threads(os.cpu_count() or 4)
disp = "cuda" if torch.cuda.is_available() else "cpu"
tipo = torch.float16 if disp == "cuda" else torch.float32
print(f"instalado em {(time.time()-t0)/60:.1f} min · rodando em {disp} com {torch.get_num_threads()} threads", flush=True)

adaptador = MotionAdapter().to(disp, tipo)
adaptador.load_state_dict(load_file(hf_hub_download("ByteDance/AnimateDiff-Lightning",
                                                    f"animatediff_lightning_{PASSOS}step_diffusers.safetensors"), device=disp))
pipe = AnimateDiffPipeline.from_pretrained("emilianJR/epiCRealism", motion_adapter=adaptador, torch_dtype=tipo).to(disp)
pipe.scheduler = EulerDiscreteScheduler.from_config(pipe.scheduler.config, timestep_spacing="trailing", beta_schedule="linear")
pipe.set_progress_bar_config(disable=True)

for n, prompt in enumerate(PROMPTS, 1):
    t = time.time()
    print(f"vídeo {n}/{len(PROMPTS)}: {QUADROS} quadros de {LARGURA}x{ALTURA} · {prompt[:60]}…", flush=True)
    saida = pipe(prompt=prompt[:300], guidance_scale=1.0, num_inference_steps=PASSOS,
                 num_frames=QUADROS, width=LARGURA, height=ALTURA,
                 generator=torch.Generator("cpu").manual_seed(SEMENTE + n),
                 callback_on_step_end=lambda p, i, ts, kw: (print(f"  passo {i + 1}/{PASSOS} · {(time.time()-t)/60:.1f} min", flush=True), kw)[1])
    export_to_video(saida.frames[0], f"/kaggle/working/video_{n}.mp4", fps=8)
    print(f"video_{n}.mp4 pronto em {(time.time()-t)/60:.1f} min", flush=True)
print(f"{len(PROMPTS)} vídeo(s) em {(time.time()-t0)/60:.1f} min no total", flush=True)
