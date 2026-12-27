#include "uberdemotools.h"
#include <windows.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <ctype.h>
#include <string>
#include <vector>
#include <math.h>

static FILE* g_output = NULL;
static unsigned long long g_files = 0;
static unsigned long long g_events = 0;

static void CrashCallback(const char* message) { fprintf(stderr, "Fatal error: %s\n", message); ExitProcess(1); }
static void MessageCallback(s32, const char*) {}
static std::string Csv(const char* value) {
    std::string out="\"";
    if(value) for(const char* p=value; *p; ++p) { if(*p=='\"') out += "\"\""; else out += *p; }
    out += "\""; return out;
}
static void Emit(const char* path, s32 gameState, s32 timeMs, s32 startMs, s32 endMs, const char* category, s32 kills, const char* weapon, s32 victim, s32 pov) {
    fprintf(g_output, "%s,%d,%d,%d,%d,%s,%d,%s,%d,%d\n", Csv(path).c_str(), gameState+1, timeMs, startMs, endMs, Csv(category).c_str(), kills, Csv(weapon).c_str(), victim, pov);
    ++g_events;
}
static const char* WeaponName(s32 mod) {
    switch(mod) {
        case udtMeanOfDeath::Rocket: return "rocket_direct";
        case udtMeanOfDeath::RocketSplash: return "rocket_splash";
        case udtMeanOfDeath::Railgun: return "railgun";
        case udtMeanOfDeath::Lightning: return "lightning";
        case udtMeanOfDeath::Plasma: return "plasma";
        case udtMeanOfDeath::PlasmaSplash: return "plasma_splash";
        case udtMeanOfDeath::Shotgun: return "shotgun";
        case udtMeanOfDeath::MachineGun: return "machinegun";
        case udtMeanOfDeath::Grenade: return "grenade";
        case udtMeanOfDeath::GrenadeSplash: return "grenade_splash";
        default: return "other";
    }
}
struct Obit { s32 attacker, target, mod; };
static bool ParseObit(Obit& o, const idEntityStateBase& e, udtProtocol::Id protocol) {
    s32 obituaryEvent=0, eventType=0;
    if(udtGetIdMagicNumber(&obituaryEvent, udtMagicNumberType::EntityEvent, (u32)udtEntityEvent::Obituary, protocol, udtMod::None) != udtErrorCode::None ||
       udtGetIdMagicNumber(&eventType, udtMagicNumberType::EntityType, (u32)udtEntityType::Event, protocol, udtMod::None) != udtErrorCode::None) return false;
    if(e.eType != eventType || e.event != obituaryEvent) return false;
    o.target=e.otherEntityNum; o.attacker=e.otherEntityNum2;
    if(o.target < 0 || o.target >= ID_MAX_CLIENTS) return false;
    if(o.attacker < 0 || o.attacker >= ID_MAX_CLIENTS) o.attacker=-1;
    if(udtGetUDTMagicNumber(&o.mod, (u32)udtMagicNumberType::MeanOfDeath, e.eventParm, (u32)protocol, (u32)udtMod::None) != udtErrorCode::None) return false;
    return true;
}

static bool legacyRails=true, scanClutch=false, scanLG=false, scanPin=false;
static int minimumKills=3, minimumAccuracy=50;

// Quake Live dm_91: health, team, scoreboard and ammo are local POV data.
struct Highlights {
    struct Duel { int start, team, score, enemies, kills, lastKill; } duel;
    struct Burst { int first,last,shots,hits; } burst;
    struct Track { int first,last,hits; } tracks[ID_MAX_CLIENTS];
    int lastTime,ammo,damage;
    bool valid,ca;
    static const char* config(udtCuContext* cu,int index){
        udtCuConfigString v={};
        return udtCuGetConfigString(cu,&v,index)==udtErrorCode::None && v.ConfigString ? v.ConfigString : "";
    }
    static int value(udtCuContext* cu,int index){
        const char* v=config(cu,index);
        return *v ? atoi(v) : -1;
    }
    void reset(udtCuContext* cu){
        *this=Highlights{};
        const std::string info=std::string("\\")+config(cu,0)+"\\";
        ca=info.find("\\g_gametype\\4\\")!=std::string::npos;
    }
    void clearBurst(){
        burst=Burst{};
        memset(tracks,0,sizeof(tracks));
    }
    // Associate damage ticks with an airborne player close to the beam.
    void track(const udtCuSnapshotMessage& snap,const idPlayerStateBase& ps,int t){
        const double yaw=ps.viewangles[1]*0.01745329252, pitch=ps.viewangles[0]*0.01745329252;
        const double fx=cos(pitch)*cos(yaw),fy=cos(pitch)*sin(yaw),fz=-sin(pitch);
        int target=-1;
        double best=36*36;
        for(u32 i=0;i<snap.EntityCount;++i){
            const auto* e=snap.Entities[i];
            if(!e || e->eType!=1 || e->clientNum<0 || e->clientNum>=ID_MAX_CLIENTS || e->clientNum==ps.clientNum)continue;
            if(e->groundEntityNum!=1023 || (e->eFlags&1))continue;
            const double x=e->pos.trBase[0]-ps.origin[0],y=e->pos.trBase[1]-ps.origin[1],z=e->pos.trBase[2]-ps.origin[2]-ps.viewheight+8;
            const double along=x*fx+y*fy+z*fz, dist=x*x+y*y+z*z-along*along;
            if(along>0 && along<800 && dist<best){best=dist;target=e->clientNum;}
        }
        if(target>=0){
            Track& tr=tracks[target];
            if(!tr.hits || t-tr.last>160)tr=Track{t,t,0};
            ++tr.hits; tr.last=t;
        }
    }
    void snapshot(const udtCuSnapshotMessage& snap,int pov){
        const auto* ps=snap.PlayerState;
        const int t=snap.ServerTimeMs;
        if(!ps || ps->clientNum!=pov || ps->stats[0]<=0 || (ps->eFlags&1)){
            valid=false;clearBurst();duel=Duel{};return;
        }
        if(scanPin && burst.shots){
            for(u32 i=0;i<snap.EntityCount;++i){
                const auto* e=snap.Entities[i];
                if(e && e->eType==1 && e->clientNum>=0 && e->clientNum<ID_MAX_CLIENTS &&
                   e->groundEntityNum!=1023 && !(e->eFlags&1))tracks[e->clientNum]=Track{};
            }
        }
        if(scanLG||scanPin){
            const int spent=ammo-ps->ammo[6],delta=ps->persistant[1]-damage;
            if(!valid || t<=lastTime || t-lastTime>200 || t-burst.last>200 || ps->weapon!=6 || spent<0 || spent>4)clearBurst();
            if(valid && t>lastTime && t-lastTime<=200 && ps->weapon==6 && spent>0 && spent<=4){
                if(!burst.shots)burst.first=t;
                burst.last=t;
                burst.shots+=spent;
                if(delta>0 && delta<=30){
                    ++burst.hits;
                    if(scanPin)track(snap,*ps,t);
                }
            }
            ammo=ps->ammo[6];damage=ps->persistant[1];
        }
        lastTime=t;valid=true;
    }
    void lgKill(const char* path,int gs,int pov,int victim,int t){
        if(!burst.shots || t-burst.last>150)return;
        if(scanLG && burst.shots>=12 && burst.hits*100>=minimumAccuracy*burst.shots)
            Emit(path,gs,t,burst.first,t,"LG_ACCURACY",1,"lightning",victim,pov);
        const Track& tr=tracks[victim];
        if(scanPin && tr.hits>=6 && tr.last-tr.first>=350 && t-tr.last<=160)
            Emit(path,gs,t,tr.first,t,"LG_PIN",1,"lightning",victim,pov);
        clearBurst();
    }
    void round(udtCuContext* cu,const udtCuSnapshotMessage& snap,const char* path,int gs,int pov,int kills){
        if(!scanClutch || !ca || !valid)return;
        const int team=snap.PlayerState->persistant[3],t=snap.ServerTimeMs;
        if(team!=1 && team!=2){duel=Duel{};return;}
        const int allies=value(cu,662+team), enemies=value(cu,665-team);
        const int score=value(cu,5+team),clock=value(cu,662);
        if(duel.team){
            if(duel.team!=team || t<duel.start || allies>1 || allies==0 || clock>0){duel=Duel{};return;}
            if(kills){duel.kills+=kills;duel.lastKill=t;}
            if(score==duel.score+1 && duel.kills>=duel.enemies && t-duel.lastKill<=4000){
                Emit(path,gs,t,duel.start,t,"CLUTCH",duel.kills,"",-1,pov);
                duel=Duel{};return;
            }
            if(score!=duel.score || (clock<0 && (!duel.kills || t-duel.lastKill>4000)))duel=Duel{};
        }else if(clock==0 && allies==1 && enemies>=2 && score>=0){
            duel=Duel{t,team,score,enemies,0,0};
        }
    }
};
class Scanner {
public:
    Scanner(): _cu(NULL), _buffer(NULL), _pov(-1), _gameState(-1), _seqCount(0), _seqFirst(0), _seqLast(0) {}
    ~Scanner() { if(_cu) udtCuDestroyContext(_cu); free(_buffer); }
    bool Init() {
        _cu=udtCuCreateContext(); if(!_cu) return false;
        udtCuSetMessageCallback(_cu, &MessageCallback);
        _buffer=(u8*)malloc(ID_MAX_MSG_LENGTH); return _buffer != NULL;
    }
    bool Process(const char* path) {
        FILE* f=NULL; if(fopen_s(&f,path,"rb")!=0 || !f) { fprintf(stderr,"cannot open %s\n",path); return false; }
        _path=path; _pov=-1; _gameState=-1; _seqCount=0; _seqWeapons.clear(); _seqFirst=0; _seqLast=0;
        u32 protocol=udtGetProtocolByFilePath(path);
        s32 err=udtCuStartParsing(_cu,protocol);
        if(err!=udtErrorCode::None) { fclose(f); return false; }
        udtCuMessageInput in; udtCuMessageOutput out; u32 keepGoing=1;
        bool ok=true;
        while(keepGoing) {
            if(fread(&in.MessageSequence,4,1,f)!=1 || fread(&in.BufferByteCount,4,1,f)!=1) break;
            if(in.MessageSequence==-1 && in.BufferByteCount==u32(-1)) break;
            if(in.BufferByteCount>ID_MAX_MSG_LENGTH || fread(_buffer,1,in.BufferByteCount,f)!=in.BufferByteCount) { ok=false; break; }
            in.Buffer=_buffer;
            err=udtCuParseMessage(_cu,&out,&keepGoing,&in);
            if(err!=udtErrorCode::None) { ok=false; break; }
            if(keepGoing) Analyze(out,protocol);
        }
        FlushSequence(); fclose(f); ++g_files; return ok;
    }
private:
    Highlights highlights{};
    void Analyze(udtCuMessageOutput& m, u32 proto) {
        if(m.IsGameState && m.GameStateOrSnapshot.GameState) { FlushSequence(); highlights.reset(_cu); ++_gameState; _pov=m.GameStateOrSnapshot.GameState->ClientNumber; return; }
        const udtCuSnapshotMessage* snap=m.GameStateOrSnapshot.Snapshot;
        if(m.IsGameState || !snap) return;
        const s32 t=snap->ServerTimeMs;
        highlights.snapshot(*snap,_pov);
        if(_seqCount && (t-_seqLast>3500 || t<_seqLast)) FlushSequence();
        u32 kills=0, rails=0; s32 lastVictim=-1; std::string weapons;
        for(u32 i=0;i<snap->ChangedEntityCount;i++) {
            const idEntityStateBase* e=snap->ChangedEntities[i]; if(!e) continue;
            Obit o; if(!ParseObit(o,*e,(udtProtocol::Id)proto)) continue;
            if(o.target==_pov){FlushSequence();highlights.valid=false;highlights.duel=Highlights::Duel{};continue;}
            if(o.attacker!=_pov || _pov<0)continue;
            if(o.mod==udtMeanOfDeath::Lightning && (scanLG || scanPin)) highlights.lgKill(_path.c_str(),_gameState,_pov,o.target,t);
            const char* weapon=WeaponName(o.mod);
            Emit(_path.c_str(),_gameState,t,t,t,"POV_KILL",1,weapon,o.target,_pov);
            ++kills; lastVictim=o.target;
            if(o.mod==udtMeanOfDeath::Railgun) ++rails;
            if(_seqWeapons.find(weapon)==std::string::npos) { if(!_seqWeapons.empty()) _seqWeapons += ";"; _seqWeapons += weapon; }
            if(o.mod==udtMeanOfDeath::Rocket || o.mod==udtMeanOfDeath::RocketSplash) {
                bool airborne=IsAirborne(*snap,o.target,(udtProtocol::Id)proto);
                if(airborne) Emit(_path.c_str(),_gameState,t,t,t,"AIR_ROCKET",1,weapon,o.target,_pov);
            }
        }
        highlights.round(_cu,*snap,_path.c_str(),_gameState,_pov,(int)kills);
        if(kills) {
            if(!_seqCount) _seqFirst=t;
            _seqLast=t; _seqCount += kills;
            if(rails>=2 && legacyRails) Emit(_path.c_str(),_gameState,t,t,t,"MULTI_FRAG_RAIL",rails,"railgun",lastVictim,_pov);
        }
    }
    bool IsAirborne(const udtCuSnapshotMessage& s, s32 client, udtProtocol::Id p) {
        s32 playerType=0;
        if(udtGetIdMagicNumber(&playerType,udtMagicNumberType::EntityType,(u32)udtEntityType::Player,p,udtMod::None)!=udtErrorCode::None) return false;
        const s32 entityNumNone=1023;
        for(u32 i=0;i<s.EntityCount;i++) { const idEntityStateBase* e=s.Entities[i]; if(e && e->eType==playerType && e->clientNum==client) return e->groundEntityNum==entityNumNone; }
        return false;
    }
    void FlushSequence() {
        if(_seqCount>=minimumKills) Emit(_path.c_str(),_gameState,_seqLast,_seqFirst,_seqLast,"KILL_SEQUENCE",_seqCount,_seqWeapons.c_str(),-1,_pov);
        _seqCount=0; _seqWeapons.clear(); _seqFirst=0; _seqLast=0;
    }
    udtCuContext* _cu; u8* _buffer; s32 _pov,_gameState,_seqCount,_seqFirst,_seqLast; std::string _path,_seqWeapons;
};

static void FindDemos(const std::string& folder, std::vector<std::string>& files) {
    std::string pattern=folder+"\\*"; WIN32_FIND_DATAA data; HANDLE h=FindFirstFileA(pattern.c_str(),&data); if(h==INVALID_HANDLE_VALUE) return;
    do { if(!strcmp(data.cFileName,".") || !strcmp(data.cFileName,"..")) continue; std::string path=folder+"\\"+data.cFileName;
        if(data.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) FindDemos(path,files);
        else { std::string lower=data.cFileName; for(size_t i=0;i<lower.size();++i) lower[i]=(char)tolower((unsigned char)lower[i]); if(lower.size()>=6 && lower.substr(lower.size()-6)==".dm_91") files.push_back(path); }
    } while(FindNextFileA(h,&data)); FindClose(h);
}
int main(int argc,char** argv) {
    if(argc<3) { fprintf(stderr,"usage: ql_frag_scan.exe <demo folder> <output.csv>\n"); return 2; }
    if(!udtSameVersion()) { fprintf(stderr,"UDT header/library version mismatch\n"); return 3; }
    fopen_s(&g_output,argv[2],"wb"); if(!g_output) { fprintf(stderr,"cannot open output CSV\n"); return 4; }
    fprintf(g_output,"Demo,GameState,ServerTimeMs,StartServerTimeMs,EndServerTimeMs,Category,Kills,Weapon,VictimClient,POVClient\n");
    udtSetCrashHandler(&CrashCallback); udtInitLibrary(); Scanner scanner; if(!scanner.Init()) { fclose(g_output); return 5; }
    std::vector<std::string> files; FindDemos(argv[1],files);
    if(files.empty()) { fprintf(stderr,"No dm_91 demos found\n"); return 6; }
    // Argument 3 lists selected categories. Preserve the old two-argument CLI.
    const std::string selection = argc>3 ? std::string(",")+argv[3]+"," : "";
    auto wants = [&](const char* key){ return selection.find(std::string(",")+key+",")!=std::string::npos; };
    legacyRails=argc<=3;
    scanClutch=wants("CLUTCH"); scanLG=wants("LG_ACCURACY"); scanPin=wants("LG_PIN");
    if(argc>4)minimumKills=atoi(argv[4]);
    if(argc>5)minimumAccuracy=atoi(argv[5]);
    if(minimumKills<3 || minimumKills>10 || minimumAccuracy<30 || minimumAccuracy>100)return 10;
    const bool legacy = scanClutch || scanLG || scanPin || argc<=3 || wants("POV_KILL") || wants("AIR_ROCKET") || wants("KILL_SEQUENCE");
    udtMultiRailPatternArg rails = {};
    rails.MinKillCount = 2;
    udtFlickRailPatternArg flick = {};
    const float rad = 0.01745329252f;
    flick.MinSpeed = 600*rad;
    flick.MinSpeedSnapshotCount = 4;
    flick.MinAngleDelta = 30*rad;
    flick.MinAngleDeltaSnapshotCount = 2;
    udtFragRunPatternArg run = {};
    run.AllowedMeansOfDeaths = ~u64(0);
    run.MinFragCount = (u32)minimumKills;
    run.TimeBetweenFragsSec = 4;
    udtMidAirPatternArg air = {};
    air.AllowedWeapons = UDT_BIT(udtWeapon::RocketLauncher) | UDT_BIT(udtWeapon::GrenadeLauncher) | UDT_BIT(udtWeapon::BFG);
    air.MinDistance = 500;
    air.MinAirTimeMs = 250;
    udtFlagCapturePatternArg capture = {};
    capture.MaxCarryTimeMs = 1200000;
    capture.AllowBaseToBase = capture.AllowMissingToBase = 1;
    udtPatternInfo patterns[udtPatternType::Count] = {};
    const char* names[udtPatternType::Count] = {};
    udtPatternSearchArg search = {};
    search.Patterns = patterns;
    search.PlayerIndex = udtPlayerIndex::FirstPersonPlayer;
    search.StartOffsetSec = search.EndOffsetSec = 1;
    auto add = [&](u32 type,const char* key,const void* args){
        if(!wants(key)) return;
        names[type]=key;
        udtPatternInfo& item=patterns[search.PatternCount++];
        item.Type=type;
        item.TypeSpecificInfo=args;
    };
    add(udtPatternType::MultiFragRails,"MULTI_FRAG_RAIL",&rails);
    add(udtPatternType::FlickRailFrags,"FLICK_RAIL",&flick);
    add(udtPatternType::FragSequences,"FRAG_RUN",&run);
    add(udtPatternType::MidAirFrags,"MID_AIR",&air);
    add(udtPatternType::FlagCaptures,"FLAG_CAPTURE",&capture);
    for(size_t base=0;base<files.size();) {
        const char* paths[32]={};
        s32 errors[32]={};
        u32 count=0;
        while(count<32 && base+count<files.size()){
            const char* path=files[base+count].c_str();
            paths[count++]=path;
            if(legacy && !scanner.Process(path)) fprintf(stderr,"parse warning: %s\n",path);
        }
        if(search.PatternCount){
            udtMultiParseArg batch={};
            batch.FilePaths=paths;
            batch.OutputErrorCodes=errors;
            batch.FileCount=count;
            batch.MaxThreadCount=1;
            udtParseArg parse={};
            parse.MessageCb=&MessageCallback;
            udtPatternSearchContext* ctx=NULL;
            udtPatternSearchResults results={};
            if(udtFindPatternsInDemoFiles(&ctx,&parse,&batch,&search)!=udtErrorCode::None ||
               udtGetSearchResults(ctx,&results)!=udtErrorCode::None) return 8;
            for(u32 j=0;j<count;++j) if(errors[j]!=udtErrorCode::None) fprintf(stderr,"parse warning: %s\n",paths[j]);
            for(u32 j=0;j<results.MatchCount;++j){
                const udtPatternMatch& hit=results.Matches[j];
                if(hit.DemoInputIndex>=count) return 9;
                for(u32 t=0;t<udtPatternType::Count;++t){
                    if(!names[t] || !(hit.Patterns & UDT_BIT(t))) continue;
                    // Undo required search padding.
                    const s32 pad=1000;
                    const s32 start=hit.StartTimeMs+pad, end=hit.EndTimeMs-pad;
                    const bool rail=t==udtPatternType::MultiFragRails || t==udtPatternType::FlickRailFrags;
                    Emit(paths[hit.DemoInputIndex],hit.GameStateIndex,end,start,end,names[t],
                         t==udtPatternType::FlickRailFrags || t==udtPatternType::MidAirFrags?1:0,rail?"railgun":"",-1,-1);
                }
            }
            udtDestroySearchContext(ctx);
        }
        base+=count;
        fprintf(stderr,"SCAN_PROGRESS %zu %zu\n",base,files.size());
    }
    fflush(g_output); fclose(g_output); g_output=NULL;
    fprintf(stderr,"Parsed %llu demos; emitted %llu event rows.\n",(unsigned long long)files.size(),g_events); return 0;
}


