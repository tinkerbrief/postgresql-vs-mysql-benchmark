#!/usr/bin/env python3
"""Render editorial figures from reconciled cell medians. Requires Pillow 13."""
import argparse,csv,os
from pathlib import Path
from PIL import Image,ImageDraw,ImageFont
NAVY='#10283f'; INK='#17334a'; MUTED='#435b6c'; BG='#f5f8fa'; GRID='#d4e0e6'
COL={'postgres':'#007d79','mysql':'#4069a3'}
LABEL={'point':'Indexed point read','join':'Join and aggregation','order':'Order transaction','mixed':'Mixed workload'}
def font(size,bold=False):
    candidates=[os.environ.get('ART015_FONT_BOLD' if bold else 'ART015_FONT',''),
      '/System/Library/Fonts/Supplemental/Arial Bold.ttf' if bold else '/System/Library/Fonts/Supplemental/Arial.ttf',
      '/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf' if bold else '/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf']
    for p in candidates:
        if p and Path(p).exists(): return ImageFont.truetype(p,size)
    return ImageFont.load_default(size=size)
def label(d,xy,s,size=38,fill=INK,bold=False):
    d.text(xy,s,font=font(size,bold),fill=fill,stroke_width=0)
def save(im,path):
    Path(path).parent.mkdir(parents=True,exist_ok=True)
    im.save(path,'WEBP',quality=92,method=6)
def chart(cells,metric,path,title,unit):
    im=Image.new('RGB',(1200,2010),BG); d=ImageDraw.Draw(im)
    label(d,(50,30),title,51,INK,True)
    label(d,(50,97),unit+' • bars: median; whiskers: repeat range',43,MUTED)
    for x,engine in [(50,'postgres'),(580,'mysql')]:
        d.rounded_rectangle((x,163,x+36,192),radius=6,fill=COL[engine])
        label(d,(x+48,154),'PostgreSQL' if engine=='postgres' else 'MySQL',44,INK,True)
    for i,w in enumerate(['point','join','order','mixed']):
        top=225+i*425
        d.rounded_rectangle((24,top,1176,top+407),radius=22,fill='white',outline=GRID,width=2)
        label(d,(50,top+14),LABEL[w],50,INK,True)
        vals=[cells[(w,c,e)] for c in (1,8,32) for e in ('postgres','mysql')]
        scale=max(float(v[metric+'_max']) for v in vals)*1.04 or 1
        for j,c in enumerate((1,8,32)):
            y=top+75+j*105
            label(d,(50,y+23),'C'+str(c),46,MUTED,True)
            for k,e in enumerate(('postgres','mysql')):
                v=cells[(w,c,e)]; med=float(v[metric+'_median']); low=float(v[metric+'_min']); high=float(v[metric+'_max'])
                yy=y+k*43; x0=192; width=670
                d.rounded_rectangle((x0,yy+5,x0+width,yy+33),radius=5,fill='#eaf0f3')
                d.rounded_rectangle((x0,yy+5,x0+max(2,int(width*med/scale)),yy+33),radius=5,fill=COL[e])
                lo=x0+int(width*low/scale); hi=x0+int(width*high/scale)
                d.line((lo,yy+19,hi,yy+19),fill=NAVY,width=3)
                d.line((lo,yy+10,lo,yy+28),fill=NAVY,width=3)
                d.line((hi,yy+10,hi,yy+28),fill=NAVY,width=3)
                val=f'{med:,.0f}' if metric=='successful_ops_per_sec' else f'{med:,.2f}'
                label(d,(880,yy-2),val,44,INK,True)
    label(d,(50,1922),'Each panel uses its own scale. C = concurrent clients.',40,MUTED)
    save(im,path)
def diagram(path):
    im=Image.new('RGB',(1200,700),BG); d=ImageDraw.Draw(im)
    label(d,(48,28),'One host, sequential runs',50,INK,True)
    d.rounded_rectangle((38,105,1162,645),radius=25,outline=GRID,width=4,fill='white')
    d.rounded_rectangle((340,130,860,260),radius=18,fill=NAVY)
    label(d,(384,145),'Go client',42,'white',True)
    label(d,(384,195),'CPU 2–3 • same pool',40,'#d7e6ee')
    d.line((600,260,600,317,300,317,300,367),fill=MUTED,width=5)
    d.line((600,317,900,317,900,367),fill=MUTED,width=5)
    for x,engine,name in [(85,'postgres','PostgreSQL'),(685,'mysql','MySQL')]:
        d.rounded_rectangle((x,367,x+430,554),radius=18,fill=COL[engine])
        label(d,(x+25,385),name,41,'white',True)
        label(d,(x+25,442),'CPU 0–1 • 2 GiB',40,'white')
    label(d,(255,580),'Only one database runs at a time',42,MUTED,True)
    save(im,path)
def main():
    p=argparse.ArgumentParser(); p.add_argument('--cells',default='results/cells.csv'); p.add_argument('--out',default='assets'); a=p.parse_args()
    with open(a.cells,newline='') as f:
        cells={(r['workload'],int(r['concurrency']),r['engine']):r for r in csv.DictReader(f) if r['class']=='total'}
    out=Path(a.out)
    chart(cells,'successful_ops_per_sec',out/'throughput.webp','Successful throughput','Operations/s')
    chart(cells,'p95_ms',out/'tail-latency.webp','Tail latency (p95)','Milliseconds')
    diagram(out/'lab-setup.webp')
if __name__=='__main__': main()
