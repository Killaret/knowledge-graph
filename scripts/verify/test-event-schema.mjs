import Ajv from 'ajv';
import { readFileSync } from 'node:fs';

const schema = JSON.parse(readFileSync(new URL('./event-schema.json', import.meta.url), 'utf8'));
const ajv = new Ajv({allErrors: true, strict: false});
const validate = ajv.compile(schema);
const valid = {ts:'2026-12-13T12:00:00Z',level:'info',service:'backend',event:'note.create.accepted',msg:'note created',layer:'interfaces',request_id:'req-1',data:{note_id:'n'}};
const cases=[
 ['valid event accepted',valid,true],
 ['missing layer rejected',{...valid,layer:undefined},false],
 ['missing event rejected',{...valid,event:undefined},false],
 ['missing request_id rejected',{...valid,request_id:undefined},false],
 ['non-string request_id rejected',{...valid,request_id:42},false],
 ['non-object data rejected',{...valid,data:'x'},false],
 ['bad level rejected',{...valid,level:'notice'},false]
];
let fail=0;
for (const [name,event,want] of cases) {
 const obj=JSON.parse(JSON.stringify(event));
 const got=validate(obj);
 if(got!==want){console.error(`FAIL ${name}: got ${got}`);fail=1}else console.log(`PASS ${name}`);
}
process.exit(fail);
