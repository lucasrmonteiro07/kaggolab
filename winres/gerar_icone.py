import sys
from PIL import Image, ImageDraw, ImageFilter
S = 1024
def icone(simples=False):
    img = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    d = ImageDraw.Draw(img)
    # fundo: quadrado arredondado escuro com leve degradê
    fundo = Image.new("RGBA", (S, S))
    fd = ImageDraw.Draw(fundo)
    for y in range(S):
        t = y / S
        c = (int(22 - 8 * t), int(28 - 10 * t), int(38 - 12 * t), 255)
        fd.line([(0, y), (S, y)], fill=c)
    mask = Image.new("L", (S, S), 0)
    ImageDraw.Draw(mask).rounded_rectangle([40, 40, S - 40, S - 40], radius=210, fill=255)
    img.paste(fundo, (0, 0), mask)
    if simples:
        return aneis(img, 250, 80, 150)
    # pinos do chip
    pino = (120, 132, 150, 255)
    for i in range(5):
        p = 292 + i * 110
        for (x0, y0, x1, y1) in [(p - 18, 150, p + 18, 250), (p - 18, S - 250, p + 18, S - 150),
                                 (150, p - 18, 250, p + 18), (S - 250, p - 18, S - 150, p + 18)]:
            d.rounded_rectangle([x0, y0, x1, y1], radius=14, fill=pino)
    # corpo do chip
    d.rounded_rectangle([230, 230, S - 230, S - 230], radius=70, fill=(32, 39, 52, 255), outline=(70, 82, 100, 255), width=10)
    return aneis(img, 135, 46, 80)

def aneis(img, r, w, desl):
    # dois anéis entrelaçados: azul (Kaggle) e âmbar (Colab)
    azul, ambar = (32, 190, 255, 255), (249, 171, 0, 255)
    cx, cy = S // 2, S // 2
    def anel(cor, dx):
        camada = Image.new("RGBA", (S, S), (0, 0, 0, 0))
        ImageDraw.Draw(camada).ellipse([cx + dx - r, cy - r, cx + dx + r, cy + r], outline=cor, width=w)
        return camada
    a, b = anel(azul, -desl), anel(ambar, desl)
    brilho = Image.alpha_composite(a, b).filter(ImageFilter.GaussianBlur(28))
    img = Image.alpha_composite(img, Image.eval(brilho, lambda v: v // 2))
    img = Image.alpha_composite(img, a)
    img = Image.alpha_composite(img, b)
    # entrelaçado: no cruzamento de cima o azul passa por cima
    topo = Image.new("L", (S, S), 0)
    ImageDraw.Draw(topo).rectangle([cx - 40, cy - r - w, cx + 40, cy], fill=255)
    img.paste(a, (0, 0), Image.composite(a.getchannel("A"), Image.new("L", (S, S), 0), topo))
    return img
base, peq = icone(), icone(True)
saida = sys.argv[1]
for n in [256, 128, 64, 48, 40, 32, 24, 20, 16]:
    (base if n > 32 else peq).resize((n, n), Image.LANCZOS).save(f"{saida}/icon-{n}.png", optimize=True)
base.resize((512, 512), Image.LANCZOS).save(f"{saida}/preview.png")
