package events

import "sync"

type Event struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

type Bus struct {
	mu    sync.RWMutex
	next  int
	subs  map[int]chan Event
	typed map[int]*typedSub
}

func New() *Bus { return &Bus{subs: make(map[int]chan Event), typed: make(map[int]*typedSub)} }

// typedSub belirli olay türlerine abonedir ve ASLA olay düşürmez: tür başına en son olay bekletilir (aynı türden art arda gelenler birleşir), tüketici yavaşsa bile son olay kaybolmaz.
type typedSub struct {
	types   map[string]bool
	mu      sync.Mutex
	pending map[string]Event
	order   []string
	signal  chan struct{}
	out     chan Event
	done    chan struct{}
}

func (s *typedSub) offer(e Event) {
	s.mu.Lock()
	if _, queued := s.pending[e.Type]; !queued {
		s.order = append(s.order, e.Type)
	}
	s.pending[e.Type] = e
	s.mu.Unlock()
	select {
	case s.signal <- struct{}{}:
	default:
	}
}

func (s *typedSub) run() {
	defer close(s.out)
	for {
		select {
		case <-s.done:
			return
		case <-s.signal:
		}
		for {
			s.mu.Lock()
			if len(s.order) == 0 {
				s.mu.Unlock()
				break
			}
			name := s.order[0]
			s.order = s.order[1:]
			e := s.pending[name]
			delete(s.pending, name)
			s.mu.Unlock()
			select {
			case s.out <- e:
			case <-s.done:
				return
			}
		}
	}
}

// SubscribeTypes yalnız verilen türlerdeki olaylara abone olur. Süzgeçli abonelik olay düşürmez (bkz. typedSub): bir tür için bekleyen olay tüketilmeden aynı türden yenisi gelirse
// ikisi tek olaya birleşir. Dönen kanal iptalde kapanır.
func (b *Bus) SubscribeTypes(types ...string) (<-chan Event, func()) {
	sub := &typedSub{types: map[string]bool{}, pending: map[string]Event{}, signal: make(chan struct{}, 1), out: make(chan Event), done: make(chan struct{})}
	for _, t := range types {
		sub.types[t] = true
	}
	b.mu.Lock()
	id := b.next
	b.next++
	b.typed[id] = sub
	b.mu.Unlock()
	go sub.run()
	var once sync.Once
	return sub.out, func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.typed, id)
			b.mu.Unlock()
			close(sub.done)
		})
	}
}

func (b *Bus) Subscribe() (<-chan Event, func()) {
	b.mu.Lock()
	id := b.next
	b.next++
	c := make(chan Event, 32)
	b.subs[id] = c
	b.mu.Unlock()
	return c, func() {
		b.mu.Lock()
		if old, ok := b.subs[id]; ok {
			delete(b.subs, id)
			close(old)
		}
		b.mu.Unlock()
	}
}

func (b *Bus) Publish(e Event) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, sub := range b.typed {
		if sub.types[e.Type] {
			sub.offer(e)
		}
	}
	for _, c := range b.subs {
		select {
		case c <- e:
		default:
		}
	}
}
