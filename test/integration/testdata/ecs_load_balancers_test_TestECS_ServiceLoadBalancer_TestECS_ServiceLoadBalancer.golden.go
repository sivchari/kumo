{
  "1 created": {
    "blue": [
      "10.63.1.4:80 healthy",
      "10.63.1.5:80 healthy"
    ],
    "green": []
  },
  "2 scaled out": {
    "blue": [
      "10.63.1.4:80 healthy",
      "10.63.1.5:80 healthy",
      "10.63.1.6:80 healthy"
    ],
    "green": []
  },
  "3 after stopping a task": {
    "blue": [
      "10.63.1.4:80 healthy",
      "10.63.1.5:80 healthy",
      "10.63.1.6:80 healthy"
    ],
    "green": []
  },
  "4 scaled in": {
    "blue": [
      "10.63.1.5:80 healthy"
    ],
    "green": []
  },
  "5 moved to green": {
    "blue": [],
    "green": [
      "10.63.1.4:80 healthy"
    ]
  },
  "6 without load balancers": {
    "blue": [],
    "green": []
  },
  "7 back to blue": {
    "blue": [
      "10.63.1.4:80 healthy"
    ],
    "green": []
  },
  "8 deleted": {
    "blue": [],
    "green": []
  }
}