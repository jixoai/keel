import {createServer} from 'node:http';
import {readFileSync} from 'node:fs';
import path from 'node:path';
const root=path.resolve(process.argv[2]);
const port=Number(process.argv[3] ?? 13784);
const server=createServer((req,res)=>{try{const name=decodeURIComponent(new URL(req.url,'http://local').pathname);const file=path.join(root,name==='/'?'index.html':name);if(!file.startsWith(root+path.sep))throw Error('path');res.setHeader('Content-Type',file.endsWith('.html')?'text/html':file.endsWith('.js')?'application/javascript':file.endsWith('.wasm')?'application/wasm':file.endsWith('.css')?'text/css':'application/octet-stream');res.end(readFileSync(file));}catch{res.statusCode=404;res.end();}});
server.listen(port,'127.0.0.1',()=>console.log(JSON.stringify({pid:process.pid,root,port})));
for(const signal of ['SIGTERM','SIGINT'])process.on(signal,()=>server.close(()=>process.exit(0)));
