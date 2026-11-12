import argparse, json, struct, sys
from pathlib import Path
from renderdoc_setup import load_renderdoc
parser=argparse.ArgumentParser(description='Export RenderDoc indexes and inspect events using JSON lines on stdin.')
parser.add_argument('capture',type=Path)
parser.add_argument('--renderdoc',type=Path)
parser.add_argument('--out',type=Path)
args=parser.parse_args()
rd=load_renderdoc(args.renderdoc)
capture=args.capture.resolve();root=(args.out or capture.parent).resolve();root.mkdir(parents=True,exist_ok=True)
rd.InitialiseReplay(rd.GlobalEnvironment(), [])
cap=rd.OpenCaptureFile(); opened=cap.OpenFile(str(capture),'',None); print(opened,flush=True)
if not opened.OK():
    cap.Shutdown();rd.ShutdownReplay();raise SystemExit(1)
result,replay=cap.OpenCapture(rd.ReplayOptions(),None); print('REPLAY',result,flush=True); cap.Shutdown()
if not result.OK() or replay is None:
    rd.ShutdownReplay();raise SystemExit(1)
def flatten(actions):
    for a in actions:
        yield a
        yield from flatten(a.children)
actions=list(flatten(replay.GetRootActions()))
textures={str(t.resourceId):t for t in replay.GetTextures()}
resources={str(t.resourceId):t.resourceId for t in replay.GetResources()}
def describe(obj,depth=0):
    if obj is None or isinstance(obj,(str,int,float,bool)):return obj
    if isinstance(obj,(bytes,bytearray)):return obj.hex()
    if isinstance(obj,rd.ShaderVariable):
        n=max(1,obj.columns*obj.rows)
        return {'name':obj.name,'type':int(obj.type),'u32':list(obj.value.u32v)[:n],'f32':list(obj.value.f32v)[:n],'members':[describe(x,depth+1) for x in obj.members]}
    if depth>9:return str(obj)
    if hasattr(obj,'__len__') and hasattr(obj,'__getitem__'):
        try:return [describe(x,depth+1) for x in obj]
        except:pass
    d={}
    for n in dir(obj):
        if n.startswith('_') or n in ['this','thisown','acquire','append','disown','next','own','rawBytes']:continue
        v=getattr(obj,n)
        if not callable(v):d[n]=describe(v,depth+1)
    return d or str(obj)
prefix=capture.stem
(root / f'{prefix}-actions.json').write_text(json.dumps([{'event':a.eventId,'flags':int(a.flags),'count':a.numIndices,'instances':a.numInstances,'outputs':[str(x) for x in a.outputs],'copyDestination':str(a.copyDestination)} for a in actions],indent=2))
(root / f'{prefix}-textures.json').write_text(json.dumps([describe(t) for t in textures.values()],indent=2))
print('READY',len(actions),'actions',len(textures),'textures',flush=True)
try:
    for line in sys.stdin:
        c=json.loads(line)
        if c.get('quit'):break
        event=c['event'];replay.SetFrameEvent(event,True);pipe=replay.GetPipelineState()
        print('EVENT',event,'VS',pipe.GetShader(rd.ShaderStage.Vertex),'FS',pipe.GetShader(rd.ShaderStage.Fragment),flush=True)
        targets=[t.resource for t in pipe.GetOutputTargets() if str(t.resource) in textures]
        if c.get('texture'):targets=[resources[c['texture']]]
        for i,t in enumerate(targets):
            if c.get('pixel'):
                x,y=c['pixel'];print('PIXEL',str(t),list(replay.PickPixel(t,x,y,rd.Subresource(),rd.CompType.Typeless).floatValue),flush=True)
            if c.get('save'):
                s=rd.TextureSave();s.resourceId=t;s.destType=rd.FileType.PNG
                filename=root/f'{prefix}-{event}-texture-{str(t).split("::")[-1]}.png'
                print('SAVE',filename,replay.SaveTexture(s,str(filename)),flush=True)
        if c.get('history'):
            x,y=c['history'];t=targets[0]
            h=replay.PixelHistory(t,x,y,rd.Subresource(),rd.CompType.Typeless)
            (root/f'{prefix}-{event}-history-{x}-{y}.json').write_text(json.dumps(describe(h),indent=2))
            print('HISTORY',len(h),flush=True)
        if c.get('state'):
            (root/f'{prefix}-{event}-state.json').write_text(json.dumps(describe(replay.GetVulkanPipelineState()),indent=2))
            for stage in [rd.ShaderStage.Vertex,rd.ShaderStage.Fragment]:
                reflection=pipe.GetShaderReflection(stage)
                if reflection:(root/f'{prefix}-{event}-shader-{stage}.spv').write_bytes(bytes(reflection.rawBytes))
                data={'resources':describe(pipe.GetReadOnlyResources(stage,True)),'samplers':describe(pipe.GetSamplers(stage,True))}
                (root/f'{prefix}-{event}-resources-{stage}.json').write_text(json.dumps(data,indent=2))
        if c.get('mesh'):
            m=replay.GetPostVSData(0,0,rd.MeshDataStage.VSOut);print('MESH',m.vertexByteStride,m.numIndices,m.status,flush=True)
            if m.vertexByteStride and m.numIndices:
                n=min(m.numIndices,500);data=bytes(replay.GetBufferData(m.vertexResourceId,m.vertexByteOffset,m.vertexByteStride*n))
                (root/f'{prefix}-{event}-mesh.bin').write_bytes(data)
                values=[list(struct.unpack_from('<4f',data,i*m.vertexByteStride)) for i in range(min(n,len(data)//m.vertexByteStride))]
                (root/f'{prefix}-{event}-mesh.json').write_text(json.dumps(values,indent=2));print('VERTICES',values[:4],flush=True)
        if c.get('debug'):
            stage=c.get('stage','vertex')
            trace=replay.DebugVertex(c.get('vertex',0),0,0,0) if stage=='vertex' else replay.DebugPixel(c['x'],c['y'],rd.DebugPixelInputs())
            (root/f'{prefix}-{event}-trace.json').write_text(json.dumps(describe(trace),indent=2))
            count=0
            if trace.debugger:
                with (root/f'{prefix}-{event}-steps.jsonl').open('w') as log:
                    while count<30000:
                        states=replay.ContinueDebug(trace.debugger)
                        if not states:break
                        for s in states:log.write(json.dumps(describe(s))+'\n')
                        count+=len(states)
            print('DEBUG',count,flush=True);replay.FreeTrace(trace)
        print('DONE',event,flush=True)
finally:
    replay.Shutdown();rd.ShutdownReplay()
