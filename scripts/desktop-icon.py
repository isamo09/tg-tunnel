#!/usr/bin/env python3
"""Rasterize the simple line-only SVG using Pillow, for Windows/macOS/Linux."""
import re, sys
from pathlib import Path
from xml.etree import ElementTree as ET
from PIL import Image, ImageDraw

root = ET.parse(Path(__file__).resolve().parents[1] / 'internal/panel/web/icon.svg').getroot()
size = 1024
scale = size / 128
image = Image.new('RGBA', (size, size))
draw = ImageDraw.Draw(image)
draw.rounded_rectangle((0, 0, size-1, size-1), radius=25*scale, fill='#080808')
for path in root.iter('{http://www.w3.org/2000/svg}path'):
    tokens = re.findall(r'[MLHVZ]|-?\d+(?:\.\d+)?', path.attrib['d'])
    width = float(path.get('stroke-width', '4')) * scale
    points = []
    cmd = None
    x = y = 0
    def stroke():
        if len(points) > 1:
            pixels = [(round(a*scale),round(b*scale)) for a,b in points]
            draw.line(pixels, fill='white', width=round(width), joint='curve')
            for a,b in pixels:
                r=width/2
                draw.ellipse((a-r,b-r,a+r,b+r),fill='white')
    while tokens:
        if tokens[0] in 'MLHVZ':
            cmd = tokens.pop(0)
        if cmd == 'M':
            stroke(); points=[]; x,y=float(tokens.pop(0)),float(tokens.pop(0));cmd='L'
        elif cmd == 'L':
            x,y=float(tokens.pop(0)),float(tokens.pop(0))
        elif cmd == 'H': x=float(tokens.pop(0))
        elif cmd == 'V': y=float(tokens.pop(0))
        elif cmd == 'Z': x,y=points[0];cmd=None
        else: raise ValueError('unsupported SVG path')
        points.append((x,y))
    stroke()
out=Path(sys.argv[1]);out.mkdir(parents=True,exist_ok=True)
image.resize((256,256),Image.Resampling.LANCZOS).save(out/'icon.png')
image.save(out/'icon.icns')
image.save(out/'icon.ico', sizes=[(16,16),(32,32),(48,48),(64,64),(128,128),(256,256)])

# Branded native Windows wizard artwork, not a screenshot of the application.
for name, dimensions, logo_size in [('wizard.bmp',(164,314),116),('wizard-small.bmp',(55,58),46)]:
    w,h=dimensions
    canvas=Image.new('RGB',dimensions)
    d=ImageDraw.Draw(canvas)
    for y in range(h):
        f=y/max(1,h-1)
        d.line((0,y,w,y),fill=(int(15+21*f),int(18+9*f),int(27+28*f)))
    logo=image.resize((logo_size,logo_size),Image.Resampling.LANCZOS)
    canvas.paste(logo,((w-logo_size)//2,(h-logo_size)//2),logo)
    canvas.save(out/name)
