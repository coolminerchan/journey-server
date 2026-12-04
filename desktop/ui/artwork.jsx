import React from 'react'
import train from './assets/hero-train.webp'
import morning from './assets/hero-morning.webp'
import harvest from './assets/hero-harvest.webp'
import rain from './assets/hero-rain.webp'
import trainBlur from './assets/train-blur.webp'
import morningBlur from './assets/morning-blur.webp'
import harvestBlur from './assets/harvest-blur.webp'
import trainThumb from './assets/garden-thumb.webp'
import morningThumb from './assets/journey-thumb.webp'
import harvestThumb from './assets/harvest-thumb.webp'
import rainThumb from './assets/rain-thumb.webp'
import nightThumb from './assets/night-thumb.webp'
import dreamThumb from './assets/dream-thumb.webp'
import morningTitle from './assets/morning-title.png'
import harvestTitle from './assets/harvest-title.png'
import shi from './assets/game-avatar.png'
import ke from './assets/avatar-ke.png'
import cocoa from './assets/avatar-ke2.png'
import fu from './assets/avatar-fu.png'
import miao from './assets/avatar-miao.png'
import guang from './assets/avatar-guang.png'
import jie from './assets/avatar-jie.png'
import li from './assets/avatar-li.png'
import tea from './assets/solo-tea.webp'
import travel from './assets/travel.webp'
import rose from './assets/rose.webp'
import reading from './assets/reading.webp'
import design from './assets/design.webp'
import harbor from './assets/harbor.webp'
import flowers from './assets/flowers.webp'
import lotus from './assets/lotus.webp'
import floating from './assets/floating.webp'
import street from './assets/street.webp'

export const portraits = [shi, ke, cocoa, fu, miao, guang]
export const guidePortraits = { login: shi, items: ke, equipment: cocoa, maps: fu, garden: miao, life: jie, social: li, other: guang }
export const artwork = {
  tea: { id: 'tea', title: '暖冬早茶', image: tea, thumb: tea, position: '50% 45%' },
  travel: { id: 'travel', title: '旅途下一站', image: travel, thumb: travel, position: '50% 35%' },
  rose: { id: 'rose', title: '玫瑰庭院', image: rose, thumb: rose, position: '50% 40%' },
  reading: { id: 'reading', title: '读书角', image: reading, thumb: reading, position: '50% 35%' },
  design: { id: 'design', title: '设计图', image: design, thumb: design, position: '50% 38%' },
  harbor: { id: 'harbor', title: '停泊', image: harbor, thumb: harbor, position: '50% 40%' },
  flowers: { id: 'flowers', title: '照料花草', image: flowers, thumb: flowers, position: '50% 40%' },
  lotus: { id: 'lotus', title: '采莲', image: lotus, thumb: lotus, position: '50% 40%' },
  floating: { id: 'floating', title: '浮水', image: floating, thumb: floating, position: '50% 40%' },
  street: { id: 'street', title: '小吃街', image: street, thumb: street, position: '50% 40%' },
  train: { id: 'train', title: '樱花列车', image: train, thumb: trainThumb, blur: trainBlur, position: '50% 28%' },
  morning: { id: 'morning', title: '启程之朝', image: morning, thumb: morningThumb, blur: morningBlur, logo: morningTitle, position: '50% 72%' },
  harvest: { id: 'harvest', title: '摘桔子', image: harvest, thumb: harvestThumb, blur: harvestBlur, logo: harvestTitle, position: '50% 33%' },
  rain: { id: 'rain', title: '避雨', image: rain, thumb: rainThumb, blur: trainBlur, position: '80% 18%' },
  night: { title: '妙与喵', thumb: nightThumb },
  dream: { title: '幻梦', thumb: dreamThumb }
}
export const roleArt = { server: { ...artwork.flowers, blur: morningBlur }, client: { ...artwork.lotus, blur: trainBlur }, capture: { ...artwork.night, blur: harvestBlur } }

export function ArtHero({ art, eyebrow, title, description, children, className = '' }) {
  return <section className={'art-hero art-' + art.id + ' ' + className}>
    <img className="art-hero-image" src={art.image} alt="" style={{ objectPosition: art.position }} />
    <div className="art-hero-overlay" />
    <div className="art-hero-copy"><span className="art-eyebrow">{eyebrow}</span><h1>{title}</h1><p>{description}</p>{children}</div>
    <div className="art-signature">{art.logo && <img src={art.logo} alt="" />}<span>映像 · {art.title}</span></div>
  </section>
}

export function ArtLink({ art, title, description, onClick }) {
  return <button type="button" className="art-link" onClick={onClick}>
    <img src={art.thumb} alt="" /><span><strong>{title}</strong><small>{description}</small></span><span className="art-link-arrow">↗</span>
  </button>
}

export function ArtHeading({ title, description, art }) {
  return <div className="page-title art-page-heading"><div><h1>{title}</h1><p>{description}</p></div><div className="heading-frames" aria-hidden="true"><img src={art.thumb} alt="" /></div></div>
}
