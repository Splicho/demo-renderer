#include "uberdemotools.h"
#include <windows.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <ctype.h>
#include <string>
#include <vector>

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

static bool legacyRails=true;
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
    void Analyze(udtCuMessageOutput& m, u32 proto) {
        if(m.IsGameState && m.GameStateOrSnapshot.GameState) { ++_gameState; _pov=m.GameStateOrSnapshot.GameState->ClientNumber; return; }
        const udtCuSnapshotMessage* snap=m.GameStateOrSnapshot.Snapshot;
        if(m.IsGameState || !snap) return;
        const s32 t=snap->ServerTimeMs;
        if(_seqCount && t-_seqLast>3500) FlushSequence();
        u32 kills=0, rails=0; s32 lastVictim=-1; std::string weapons;
        for(u32 i=0;i<snap->ChangedEntityCount;i++) {
            const idEntityStateBase* e=snap->ChangedEntities[i]; if(!e) continue;
            Obit o; if(!ParseObit(o,*e,(udtProtocol::Id)proto) || o.attacker!=_pov || o.target==_pov) continue;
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
        if(_seqCount>=2) Emit(_path.c_str(),_gameState,_seqLast,_seqFirst,_seqLast,"KILL_SEQUENCE",_seqCount,_seqWeapons.c_str(),-1,_pov);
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
    const bool legacy = argc<=3 || wants("POV_KILL") || wants("AIR_ROCKET") || wants("KILL_SEQUENCE");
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
    run.MinFragCount = 4;
    run.TimeBetweenFragsSec = 4;
    udtMidAirPatternArg air = {};
    air.AllowedWeapons = UDT_BIT(udtWeapon::RocketLauncher) | UDT_BIT(udtWeapon::GrenadeLauncher) | UDT_BIT(udtWeapon::BFG);
    air.MinDistance = 500;
    air.MinAirTimeMs = 250;
    udtFlagCapturePatternArg capture = {};
    capture.MaxCarryTimeMs = 1200000;
    capture.AllowBaseToBase = capture.AllowMissingToBase = 1;
    udtMatchPatternArg match = {};
    udtChatPatternRule rule = {};
    rule.Pattern = argc>4 ? argv[4] : "";
    rule.ChatOperator = udtChatOperator::Contains;
    rule.IgnoreColorCodes = rule.SearchTeamChat = 1;
    udtChatPatternArg chat = {};
    chat.Rules = &rule;
    chat.RuleCount = 1;
    if(wants("CHAT") && !*rule.Pattern) return 7;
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
    add(udtPatternType::Matches,"MATCH",&match);
    add(udtPatternType::Chat,"CHAT",&chat);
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
                    // Undo required search padding. Matches have their own time bounds.
                    const s32 pad=t==udtPatternType::Matches?0:1000;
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


