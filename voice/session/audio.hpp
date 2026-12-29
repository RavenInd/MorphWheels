// MorphWheels Mic Check. Device and PCM conversion.
#pragma once
#include <algorithm>
#include <array>
#include <cmath>
#include <cstdint>
#include <cstring>
#include <cstdio>
#include <string>
#include <vector>
using std::wstring;
using std::vector;
namespace route {
struct Device {
    wstring id, name;
    bool capture;
    unsigned state;
    bool live() const {return state==1;}
    bool has(const wstring& key) const {
        wstring s=name;
        for(auto& ch:s) {
            if(ch>=L'A'&&ch<=L'Z')ch+=L'a'-L'A';
            if(ch>=L'А'&&ch<=L'Я')ch+=L'а'-L'А';
        }
        return s.find(key)!=wstring::npos;
    }
};
struct Format {
    unsigned rate=48000, channels=2, bytes=4;
    bool fp=true;
    bool valid() const {
        return rate>=8000&&rate<=384000&&channels>=1&&channels<=32&&
               (fp?bytes==4:(bytes>=2&&bytes<=4));
    }
    double read(const uint8_t* p)const{
        if(fp){
            float v;std::memcpy(&v,p,4);return std::isfinite(v)?std::clamp(double(v),-1.,1.):0.;
        }
        uint32_t bits=0;
        for(unsigned j=0;j<bytes;j++)bits|=uint32_t(p[j])<<(8*j);
        const int64_t sign=int64_t(1)<<(8*bytes-1);
        return double(int64_t(bits^sign)-sign)/double(sign);
    }
    void write(uint8_t* p,double v)const{
        if(fp){float f=(float)v;std::memcpy(p,&f,4);return;}
        const uint32_t q=static_cast<uint32_t>(std::llround(v*((1LL<<(8*bytes-1))-1)));
        for(unsigned j=0;j<bytes;j++)p[j]=uint8_t(q>>(j*8));
    }
};
}
